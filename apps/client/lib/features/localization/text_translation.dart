/// Detects foreign (Latin-script) text that should be offered for translation
/// into Russian. Digits and punctuation are ignored; short strings (titles
/// like "Ok", "2024") never trigger a translation request.
///
/// Returns true when the trimmed text is at least 12 characters long, Latin
/// letters are at least 40% of all Latin+Cyrillic letters and Cyrillic letters
/// are less than 20%.
bool needsRussianTranslation(String text) {
  final trimmed = text.trim();
  if (trimmed.runes.length < 12) return false;
  final latin = _countLatin(trimmed);
  final cyrillic = _countCyrillic(trimmed);
  final letters = latin + cyrillic;
  if (letters == 0) return false;
  final latinShare = latin / letters;
  final cyrillicShare = cyrillic / letters;
  return latinShare >= 0.4 && cyrillicShare < 0.2;
}

int _countLatin(String text) {
  var count = 0;
  for (final rune in text.runes) {
    if (_isLatinRune(rune)) count++;
  }
  return count;
}

int _countCyrillic(String text) {
  var count = 0;
  for (final rune in text.runes) {
    if (_isCyrillicRune(rune)) count++;
  }
  return count;
}

bool _isLatinRune(int rune) {
  if (rune >= 0x41 && rune <= 0x5A) return true;
  if (rune >= 0x61 && rune <= 0x7A) return true;
  // Latin-1 Supplement (À-Ö, Ø-ö, ø-ÿ), excluding × (0xD7) and ÷ (0xF7).
  if (rune >= 0xC0 && rune <= 0xD6) return true;
  if (rune >= 0xD8 && rune <= 0xF6) return true;
  if (rune >= 0xF8 && rune <= 0xFF) return true;
  // Latin Extended-A/B.
  if (rune >= 0x0100 && rune <= 0x024F) return true;
  return false;
}

bool _isCyrillicRune(int rune) {
  if (rune >= 0x0400 && rune <= 0x04FF) return true;
  if (rune >= 0x0500 && rune <= 0x052F) return true;
  return false;
}
