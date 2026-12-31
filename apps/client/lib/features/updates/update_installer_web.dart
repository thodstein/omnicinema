import 'package:url_launcher/url_launcher.dart';

import 'update_installer_base.dart';
import 'update_manifest.dart';

/// Web/PWA builds cannot replace themselves; the update button opens the
/// download link in a new tab and never downloads the file into memory.
UpdateInstaller createDefaultInstaller({required String platformKey}) {
  return WebUpdateInstaller();
}

class WebUpdateInstaller implements UpdateInstaller {
  @override
  bool get downloadToFile => false;

  @override
  Future<String> prepareTarget(UpdateAsset asset, {int build = 0}) async {
    throw UnsupportedError(
      'На web обновление скачивается через браузер, файл не создаётся.',
    );
  }

  @override
  Future<InstallResult> installFile(UpdateAsset asset, String path) async {
    throw UnsupportedError(
      'На web обновление скачивается через браузер, файл не создаётся.',
    );
  }

  @override
  Future<InstallResult> installLink(UpdateAsset asset) async {
    final candidates = asset.candidateUrls(const []);
    for (final candidate in candidates) {
      final uri = Uri.tryParse(candidate);
      if (uri == null) continue;
      var opened = false;
      try {
        opened = await launchUrl(uri, mode: LaunchMode.externalApplication);
      } catch (_) {
        opened = false;
      }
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
