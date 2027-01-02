import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';

class Session {
  Session(Map<String, dynamic> j)
    : id = j['id'],
      title = (j['title'] as String).isEmpty ? 'New session' : j['title'],
      engine = j['engine'],
      updated = DateTime.parse(j['updated']).toLocal(),
      running = j['running'],
      pinned = j['pinned'] ?? false,
      suggestion = j['suggestion'] ?? '';

  final String id, title, engine, suggestion; // suggestion: what the owner may ask next
  final DateTime updated;
  final bool running, pinned;
}

class Message {
  Message(Map<String, dynamic> j)
    : id = j['id'],
      role = j['role'],
      text = j['text'],
      reason = j['reason'] ?? '',
      rating = j['rating'] ?? 0,
      files = [for (final f in j['files'] ?? []) FileInfo(f)];

  final int id, rating; // rating: 1, -1 or 0 for none
  final String role, text; // role: user, assistant or step
  final String reason; // why Kairo started this request itself
  final List<FileInfo> files;
}

class FileInfo {
  FileInfo(Map<String, dynamic> j) : id = j['id'], name = j['name'], kind = j['kind'], size = j['size'], path = j['path'], gone = j['gone'] ?? false;

  final int id, size;
  final String name, kind; // kind: image, pdf, audio or file
  final String? path; // only on the laptop itself
  final bool gone; // deleted on the laptop, after 30 days
}

class Approval {
  Approval(Map<String, dynamic> j) : id = j['id'], session = j['session'], about = j['about'] ?? '', question = j['question'], reason = j['reason'], always = j['always'] ?? '';

  final String id, session, question, reason;
  final String about; // the question in plain words, by Kairo itself
  final String always; // a button that also allows it from now on, empty for none
}

class ApiError implements Exception {
  ApiError(this.status, this.message);
  final int status;
  final String message;
  @override
  String toString() => message;
}

/// Talks to Kairo: over its private socket on the same computer, or over
/// Tailscale with the token this device got when it was paired.
class Api {
  Api.local(String socket) : _base = Uri.parse('http://kairo'), _token = null {
    _http.connectionFactory = (uri, proxyHost, proxyPort) => Socket.startConnect(InternetAddress(socket, type: InternetAddressType.unix), 0);
  }

  Api.remote(String address, String token) : _base = Uri.parse('http://$address'), _token = token;

  final Uri _base;
  final String? _token;
  final _http = HttpClient()..connectionTimeout = const Duration(seconds: 8);

  static Future<String> pair(String address, String code, String name) async {
    final api = Api.remote(address, '');
    try {
      final out = await api.call('POST', '/pair', {'code': code, 'name': name});
      return out['token'];
    } finally {
      api.close();
    }
  }

  Future<HttpClientResponse> _open(String method, String path, [Object? body]) async {
    final request = await _http.openUrl(method, _base.resolve(path));
    if (_token != null) request.headers.set('Authorization', 'Bearer $_token');
    if (body != null) request.add(utf8.encode(jsonEncode(body)));
    final response = await request.close();
    if (response.statusCode >= 300) {
      final text = await utf8.decodeStream(response);
      throw ApiError(response.statusCode, text.trim());
    }
    return response;
  }

  String? get token => _token;
  Uri url(String path) => _base.resolve(path);

  Future<FileInfo> upload(String name, int size, Stream<List<int>> data) async {
    final request = await _http.openUrl('POST', _base.resolve('/api/files?name=${Uri.encodeQueryComponent(name)}'));
    if (_token != null) request.headers.set('Authorization', 'Bearer $_token');
    request.contentLength = size;
    await request.addStream(data);
    final response = await request.close();
    final text = await utf8.decodeStream(response);
    if (response.statusCode >= 300) throw ApiError(response.statusCode, text.trim());
    return FileInfo(jsonDecode(text));
  }

  Future<Uint8List> bytes(int file, [String part = '?view']) async {
    final out = BytesBuilder(copy: false);
    await (await _open('GET', '/api/files/$file$part')).forEach(out.add);
    return out.takeBytes();
  }

  Future<dynamic> call(String method, String path, [Object? body, Duration timeout = const Duration(seconds: 20)]) => () async {
    final text = await utf8.decodeStream(await _open(method, path, body));
    return text.isEmpty ? null : jsonDecode(text);
  }().timeout(timeout);

  Stream<Map<String, dynamic>> events() async* {
    final response = await _open('GET', '/events').timeout(const Duration(seconds: 10));
    // Kairo sends a beat every 20 seconds, so silence means the line is dead.
    yield* response
        .timeout(const Duration(seconds: 50))
        .transform(utf8.decoder)
        .transform(const LineSplitter())
        .map((line) => jsonDecode(line) as Map<String, dynamic>);
  }

  void close() => _http.close(force: true);
}
