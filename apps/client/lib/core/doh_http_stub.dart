/// Web builds use the browser networking stack; no dart:io overrides exist.
void installDohHttpOverrides() {}

/// Web builds have no dart:io HTTP proxy override; no-op.
void setRuntimeHttpProxy(String? proxyUrl) {}

/// Web builds have no dart:io proxy directive.
String runtimeProxyDirective(Uri uri) => 'DIRECT';

/// Web builds never expose a runtime HTTP proxy.
String? get runtimeHttpProxy => null;
