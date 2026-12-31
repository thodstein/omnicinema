/// Web/stub stand-in for `dart:io`'s `Directory` so the public DVR API keeps
/// the `Future<Directory> Function()?` shape on every target.
class DvrDirectory {
  const DvrDirectory(this.path);

  final String path;
}
