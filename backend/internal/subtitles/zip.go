// Адаптировано из LavX/bazarr-provider-catalog (providers/subf2m, MIT):
// bounded ZIP-распаковка субтитров с выбором файла по сезону/серии.
package subtitles

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

const (
	// MaxZipEntries limits how many members a subtitle archive may declare.
	MaxZipEntries = 64
	// MaxZipArchiveUncompressed bounds the declared total uncompressed size of
	// an archive to reject zip bombs before reading anything.
	MaxZipArchiveUncompressed = 64 << 20
	// MaxZipEntryUncompressed bounds a single declared archive member.
	MaxZipEntryUncompressed = 32 << 20
)

// ZipSelectOptions configures subtitle selection inside an archive.
type ZipSelectOptions struct {
	// MaxBytes bounds the extracted subtitle payload. Zero means the default
	// 4 MiB ceiling; values above 4 MiB are capped at 4 MiB.
	MaxBytes int64
	Season   int
	Episode  int
}

var (
	zipSxxExxRe = regexp.MustCompile(`(?i)s0*(\d{1,2})[\s._-]*e0*(\d{1,3})`)
	zipNxNNRe   = regexp.MustCompile(`(?i)(?:^|[^0-9a-z])0*(\d{1,2})x0*(\d{1,3})(?:[^0-9a-z]|$)`)
	zipNumberRe = regexp.MustCompile(`(?:^|[^0-9a-z])(\d{1,3})(?:[^0-9a-z]|$)`)
	zipSuffixes = []string{".srt", ".vtt", ".ass", ".ssa"}
	zipForcedRe = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(?:forced|foreign[^a-z0-9]+parts[^a-z0-9]+only)(?:[^a-z0-9]|$)`)
	zipSDHRe    = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(?:sdh|hi)(?:[^a-z0-9]|$)`)
)

func isZipArchive(data []byte) bool {
	return len(data) >= 4 && data[0] == 'P' && data[1] == 'K' &&
		((data[2] == 0x03 && data[3] == 0x04) || (data[2] == 0x05 && data[3] == 0x06) || (data[2] == 0x07 && data[3] == 0x08))
}

// ExtractSubtitleFromZip unpacks a single subtitle member from a ZIP archive
// with strict bounds:
//   - entry count is capped at MaxZipEntries;
//   - path traversal / absolute paths / drive prefixes reject the archive;
//   - declared uncompressed sizes are bounded and the read itself is limited to
//     maxBytes (zip bombs are rejected, not truncated);
//   - only .srt/.vtt/.ass/.ssa members are considered; episode/season hints
//     choose the matching member when present.
//
// It returns the raw member bytes (no charset conversion) and the member name.
func ExtractSubtitleFromZip(data []byte, opts ZipSelectOptions) ([]byte, string, error) {
	if len(data) == 0 {
		return nil, "", errors.New("пустой ZIP-архив")
	}
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, "", fmt.Errorf("некорректный ZIP-архив: %w", err)
	}
	if len(reader.File) == 0 {
		return nil, "", errors.New("ZIP-архив не содержит файлов")
	}
	if len(reader.File) > MaxZipEntries {
		return nil, "", fmt.Errorf("слишком много файлов в ZIP-архиве: %d (лимит %d)", len(reader.File), MaxZipEntries)
	}
	limit := zipExtractLimit(opts.MaxBytes)
	type candidate struct {
		file  *zip.File
		name  string
		score int
	}
	var (
		candidates     []candidate
		declaredTotal  uint64
		hasForcedEntry bool
	)
	for _, file := range reader.File {
		norm, err := sanitizeZipEntryName(file.Name)
		if err != nil {
			return nil, "", err
		}
		if file.UncompressedSize64 > MaxZipEntryUncompressed {
			return nil, "", fmt.Errorf("файл %q в ZIP-архиве слишком большой: %d байт", norm, file.UncompressedSize64)
		}
		declaredTotal += file.UncompressedSize64
		if declaredTotal > MaxZipArchiveUncompressed {
			return nil, "", errors.New("ZIP-архив превышает допустимый суммарный размер распаковки")
		}
		if file.FileInfo().IsDir() || strings.HasSuffix(file.Name, "/") || strings.HasSuffix(file.Name, "\\") {
			continue
		}
		if isIgnoredZipEntry(norm) || subtitleExtForZip(norm) == "" {
			continue
		}
		if zipForcedRe.MatchString(norm) {
			hasForcedEntry = true
			continue
		}
		score := zipEntryScore(norm, opts.Season, opts.Episode)
		candidates = append(candidates, candidate{file: file, name: norm, score: score})
	}
	if len(candidates) == 0 {
		if hasForcedEntry {
			return nil, "", errors.New("ZIP-архив содержит только forced-субтитры")
		}
		return nil, "", errors.New("ZIP-архив не содержит файлов субтитров (.srt/.vtt/.ass/.ssa)")
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i].score != candidates[j].score {
			return candidates[i].score > candidates[j].score
		}
		return candidates[i].name < candidates[j].name
	})
	selected := candidates[0]
	if selected.file.UncompressedSize64 > uint64(limit) {
		return nil, "", fmt.Errorf("распакованный файл %q больше лимита %d байт", selected.name, limit)
	}
	rc, err := selected.file.Open()
	if err != nil {
		return nil, "", fmt.Errorf("чтение файла %q из ZIP-архива: %w", selected.name, err)
	}
	defer rc.Close()
	content, err := io.ReadAll(io.LimitReader(rc, limit+1))
	if err != nil {
		return nil, "", fmt.Errorf("распаковка файла %q: %w", selected.name, err)
	}
	if int64(len(content)) > limit {
		return nil, "", fmt.Errorf("распакованный файл %q больше лимита %d байт", selected.name, limit)
	}
	if len(content) == 0 {
		return nil, "", fmt.Errorf("файл %q в ZIP-архиве пуст", selected.name)
	}
	return content, selected.name, nil
}

func zipExtractLimit(maxBytes int64) int64 {
	if maxBytes <= 0 || maxBytes > maxExtractedSubtitleBytes {
		return maxExtractedSubtitleBytes
	}
	return maxBytes
}

// sanitizeZipEntryName rejects path traversal, absolute paths, drive prefixes
// and NUL bytes (zip slip / malicious archive safeguards).
func sanitizeZipEntryName(name string) (string, error) {
	if strings.ContainsRune(name, 0) {
		return "", errors.New("ZIP-архив содержит некорректное имя файла")
	}
	normalized := strings.ReplaceAll(name, "\\", "/")
	if strings.HasPrefix(normalized, "/") {
		return "", fmt.Errorf("ZIP-архив содержит абсолютный путь %q", name)
	}
	if len(normalized) >= 2 && normalized[1] == ':' {
		return "", fmt.Errorf("ZIP-архив содержит путь с диском %q", name)
	}
	for _, segment := range strings.Split(normalized, "/") {
		if segment == ".." {
			return "", fmt.Errorf("ZIP-архив содержит path traversal %q", name)
		}
	}
	cleaned := path.Clean(normalized)
	if cleaned == "." || strings.HasPrefix(cleaned, "../") || strings.HasPrefix(cleaned, "/") {
		return "", fmt.Errorf("ZIP-архив содержит недопустимый путь %q", name)
	}
	return cleaned, nil
}

func isIgnoredZipEntry(norm string) bool {
	segments := strings.Split(norm, "/")
	for _, segment := range segments {
		lower := strings.ToLower(segment)
		if lower == "__macosx" || strings.HasPrefix(lower, ".") && lower != "." {
			return true
		}
	}
	return false
}

func subtitleExtForZip(name string) string {
	lower := strings.ToLower(name)
	for _, ext := range zipSuffixes {
		if strings.HasSuffix(lower, ext) {
			return ext
		}
	}
	return ""
}

// zipEntryScore ranks archive members: matching episode/season first, then
// non-SDH, then preferred extension, then deterministic name order.
func zipEntryScore(name string, season, episode int) int {
	base := strings.ToLower(path.Base(name))
	score := 0
	ext := subtitleExtForZip(base)
	switch ext {
	case ".srt":
		score += 4
	case ".vtt":
		score += 3
	case ".ass":
		score += 2
	case ".ssa":
		score += 1
	}
	if zipSDHRe.MatchString(base) {
		score -= 5
	}
	if episode > 0 {
		matched := false
		for _, m := range zipSxxExxRe.FindAllStringSubmatch(base, -1) {
			s, _ := strconv.Atoi(m[1])
			e, _ := strconv.Atoi(m[2])
			if e == episode && (season <= 0 || s == season) {
				matched = true
				break
			}
		}
		if !matched {
			for _, m := range zipNumberRe.FindAllStringSubmatch(base, -1) {
				if value, err := strconv.Atoi(m[1]); err == nil && value == episode {
					if season <= 0 || !hasConflictingSeason(base, season, episode) {
						matched = true
						break
					}
				}
			}
		}
		if matched {
			score += 50
		} else {
			// A member that names a different episode should not win over a
			// single unnamed file, but stays as a fallback when it is the only
			// candidate.
			score -= 10
		}
	}
	return score
}

// hasConflictingSeason reports whether base carries an SxxExx marker for a
// different season than the requested one.
func hasConflictingSeason(base string, season, episode int) bool {
	for _, m := range zipSxxExxRe.FindAllStringSubmatch(base, -1) {
		s, _ := strconv.Atoi(m[1])
		e, _ := strconv.Atoi(m[2])
		if s != season && e == episode {
			return true
		}
	}
	return false
}

// decodeZipSubtitleToUTF8 extracts the best subtitle member and re-encodes it
// to UTF-8 when it is CP1251/Windows-1251 (invalid UTF-8). It is used by
// providers that download ZIP archives.
func decodeZipSubtitleToUTF8(data []byte, opts ZipSelectOptions, encoding string) ([]byte, error) {
	raw, _, err := ExtractSubtitleFromZip(data, opts)
	if err != nil {
		return nil, err
	}
	return []byte(decodeProviderText(raw, encoding)), nil
}
