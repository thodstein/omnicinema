import 'dart:typed_data';

import 'package:url_launcher/url_launcher.dart';

import 'update_installer_base.dart';
import 'update_manifest.dart';

/// Web/PWA builds cannot replace themselves; the update button opens the
/// download link in a new tab.
UpdateInstaller createDefaultInstaller({required String platformKey}) {
  return WebUpdateInstaller();
}

class WebUpdateInstaller implements UpdateInstaller {
  @override
  Future<InstallResult> install(UpdateAsset asset, Uint8List? bytes) async {
    final candidates = asset.candidateUrls(const []);
    for (final candidate in candidates) {
      final uri = Uri.tryParse(candidate);
      if (uri == null) continue;
      final opened = await launchUrl(uri, mode: LaunchMode.externalApplication);
      if (opened) {
        return const InstallResult(
          installed: true,
          openedLink: true,
          message: 'Открыта страница загрузки в новой вкладке. После скачивания распакуйте архив и обновите файлы PWA.',
        );
      }
    }
    return const InstallResult(
      installed: false,
      openedLink: true,
      message: 'Не удалось открыть ссылку на скачивание. Откройте раздел «Releases» репозитория вручную.',
    );
  }
}
