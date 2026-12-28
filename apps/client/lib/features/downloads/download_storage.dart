import 'download_storage_contract.dart';
import 'download_storage_io.dart'
    if (dart.library.js_interop) 'download_storage_web.dart'
    as impl;

export 'download_storage_contract.dart';

DownloadStorage createDefaultDownloadStorage() =>
    impl.createDefaultDownloadStorage();
