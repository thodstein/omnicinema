import 'dvr_storage_contract.dart';
import 'dvr_storage_io.dart'
    if (dart.library.js_interop) 'dvr_storage_web.dart'
    as impl;

export 'dvr_storage_contract.dart';

DvrStorage createDefaultDvrStorage() => impl.createDefaultDvrStorage();
