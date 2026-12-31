/// Result of streaming a downloaded update response into a temporary file.
///
/// [size] is the number of bytes written and [sha256] is the lowercase hex
/// SHA-256 digest of exactly those bytes.
typedef UpdateFileWriteResult = ({int size, String sha256});
