import 'dart:async';
import 'dart:convert';
import 'dart:typed_data';

import 'package:http/http.dart' as http;

import '../localization/localization_api.dart';
import '../localization/localization_models.dart';
import 'vault_models.dart';

class VaultApiException implements Exception {
  VaultApiException(this.message, {this.statusCode = 0});

  final String message;
  final int statusCode;

  bool get isAuthError => statusCode == 401 || statusCode == 403;

  @override
  String toString() => message;
}

/// Client for hidden Vault routes (`X-Vault-Token` header, Bearer Hub auth).
class VaultApi {
  VaultApi({required this.client});

  final http.Client client;

  Future<List<VaultItem>> fetchCatalog(
    HubSettings settings,
    String vaultToken, {
    String query = '',
  }) async {
    final base = normalizeHubBaseUrl(settings.baseUrl);
    var uri = Uri.parse('$base/api/v1/vault/adult/catalog');
    if (query.trim().isNotEmpty) {
      uri = uri.replace(queryParameters: {'q': query.trim()});
    }
    final response = await client
        .get(
          uri,
          headers: {
            'Authorization': 'Bearer ${settings.token.trim()}',
            'X-Vault-Token': vaultToken,
            'Accept': 'application/json',
          },
        )
        .timeout(const Duration(seconds: 25));
    if (response.statusCode < 200 || response.statusCode >= 300) {
      var message = 'Vault-каталог недоступен';
      try {
        final decoded = jsonDecode(utf8.decode(response.bodyBytes));
        if (decoded is Map<String, dynamic> && decoded['error'] is String) {
          message = decoded['error'] as String;
        }
      } catch (_) {}
      throw VaultApiException(message, statusCode: response.statusCode);
    }
    try {
      final decoded = jsonDecode(utf8.decode(response.bodyBytes));
      if (decoded is Map<String, dynamic>) {
        final raw = (decoded['items'] as List?) ?? const [];
        return raw
            .whereType<Map<String, dynamic>>()
            .map(VaultItem.fromJson)
            .where((item) => item.id.isNotEmpty)
            .toList(growable: false);
      }
    } catch (_) {
      // fall through
    }
    throw VaultApiException(
      'Некорректный ответ Vault-каталога',
      statusCode: response.statusCode,
    );
  }

  /// Downloads a poster into memory only (never written to disk).
  Future<Uint8List> fetchPosterBytes(String url) async {
    final uri = Uri.tryParse(url);
    if (uri == null || !(uri.scheme == 'http' || uri.scheme == 'https')) {
      throw VaultApiException('Некорректная ссылка на постер');
    }
    final response = await client
        .get(uri, headers: {'Accept': 'image/*'})
        .timeout(const Duration(seconds: 20));
    if (response.statusCode < 200 || response.statusCode >= 300) {
      throw VaultApiException(
        'Постер недоступен (${response.statusCode})',
        statusCode: response.statusCode,
      );
    }
    final bytes = response.bodyBytes;
    if (bytes.isEmpty || bytes.length > 4 * 1024 * 1024) {
      throw VaultApiException('Постер слишком большой или пустой');
    }
    return bytes;
  }
}
