package release

import "testing"

func TestParseReleaseNames(t *testing.T) {
	cases := []struct {
		name string
		want Info
	}{
		{
			name: "Dune.Part.Two.2024.2160p.UHD.BluRay.Remux.DV.HDR.HEVC.DTS-HD.MA.7.1-Example",
			want: Info{Quality: "4K_DV", Codec: "HEVC"},
		},
		{
			name: "Фильм (2023) 2160p HDR10 WEB-DL x265 Дубляж [Rus Sub]",
			want: Info{Quality: "4K_HDR", Codec: "HEVC", VoiceStudio: "Дубляж", HasRUSubs: true},
		},
		{
			name: "Movie.2022.2160p.WEB-DL.AV1",
			want: Info{Quality: "4K", Codec: "AV1"},
		},
		{
			name: "LostFilm.S01E02.1080p.WEB-DL.x264",
			want: Info{Quality: "1080p", Codec: "AVC", VoiceStudio: "LostFilm", Season: 1, Episode: 2},
		},
		{
			name: "Сериал.Сезон 2.Серия 5.720p.Кубик в Кубе.Rus Eng Sub",
			want: Info{Quality: "720p", VoiceStudio: "Кубик в Кубе", HasRUSubs: true, Season: 2, Episode: 5},
		},
		{
			name: "Old.Movie.2001.DVDRip.XviD",
			want: Info{Quality: "SD", HasRUSubs: false},
		},
		{
			name: "Some.Release.Name",
			want: Info{Quality: "Auto"},
		},
		{
			name: "Film.2020.1080p.WEB-DL.H.264.AniLibria",
			want: Info{Quality: "1080p", Codec: "AVC", VoiceStudio: "AniLibria"},
		},
		{
			name: "Film.2020.1080p.WEB-DL.H.265.Sony Sci-Fi",
			want: Info{Quality: "1080p", Codec: "HEVC", VoiceStudio: "Sony Sci-Fi"},
		},
	}
	for _, tc := range cases {
		got := Parse(tc.name)
		if got != tc.want {
			t.Errorf("Parse(%q)\n got  %+v\n want %+v", tc.name, got, tc.want)
		}
	}
}

func TestDVDRipIsNotDolbyVision(t *testing.T) {
	info := Parse("Movie.2001.DVDRip.1080p.AVC")
	if info.Quality != "1080p" {
		t.Fatalf("DVDRip must not count as Dolby Vision, got quality %q", info.Quality)
	}
	info = Parse("Movie.2001.2160p.DVDRip")
	if info.Quality != "4K" {
		t.Fatalf("2160p DVDRip without real DV/HDR must be 4K, got %q", info.Quality)
	}
}

func TestNormalizeStudio(t *testing.T) {
	if NormalizeStudio("  LostFilm ") != "lostfilm" || NormalizeStudio("Кубик  в Кубе") != "кубик в кубе" {
		t.Fatal("NormalizeStudio mismatch")
	}
}
