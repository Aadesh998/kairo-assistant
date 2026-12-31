import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:kairo_app/api.dart';
import 'package:kairo_app/model.dart';

/// A small Kairo that keeps ten sessions and tells every client about changes.
class FakeKairo {
  late HttpServer server;
  final streams = <HttpResponse>[];
  final messages = <Map<String, dynamic>>[];

  Future<void> start(Object address, int port) async {
    server = await HttpServer.bind(address, port);
    server.listen((r) async {
      final body = await utf8.decodeStream(r);
      final out = r.response;
      if (server.address.type != InternetAddressType.unix && r.headers.value('authorization') != 'Bearer good') {
        out.statusCode = 401;
        return out.close().ignore();
      }
      switch (r.uri.path) {
        case '/events':
          out.bufferOutput = false;
          streams.add(out);
          out.writeln('{"kind":"hello"}');
          return;
        case '/api/state':
          out.write(jsonEncode({
            'name': 'Kairo',
            'owner': 'Aadesh Kumar',
            'approvals': [],
            'sessions': [
              for (var i = 0; i < 10; i++) {'id': 's$i', 'title': 'Session $i', 'engine': 'auto', 'updated': '2026-12-31T10:00:00Z', 'running': false},
            ],
          }));
        case '/api/sessions/s3/messages' when r.method == 'POST':
          messages.add({'id': messages.length + 1, 'role': 'user', 'text': jsonDecode(body)['text']});
          for (final s in streams) {
            s.writeln('{"kind":"message","session":"s3"}');
            s.writeln('{"kind":"message","session":"s3"}');
          }
        case '/api/sessions/s3/messages':
          final after = int.parse(r.uri.queryParameters['after']!);
          out.write(jsonEncode([for (final m in messages) if (m['id'] > after) m]));
      }
      await out.close();
    });
  }
}

Future<void> until(bool Function() ok) async {
  for (var i = 0; i < 300 && !ok(); i++) {
    await Future.delayed(const Duration(milliseconds: 10));
  }
  expect(ok(), isTrue);
}

void main() {
  test('two devices show the same sessions and messages', () async {
    final kairo = FakeKairo();
    await kairo.start(InternetAddress.loopbackIPv4, 0);
    final address = '127.0.0.1:${kairo.server.port}';
    final desktop = Model(Api.remote(address, 'good')), phone = Model(Api.remote(address, 'good'));
    await until(() => desktop.sessions.length == 10 && phone.sessions.length == 10);
    await desktop.show('s3');
    await phone.show('s3');
    await phone.send('from the phone');
    await desktop.send('from the desktop');
    await until(() => desktop.messages.length == 2 && phone.messages.length == 2);
    await Future.delayed(const Duration(milliseconds: 100));
    expect([for (final m in desktop.messages) m.text], ['from the phone', 'from the desktop']);
    expect([for (final m in phone.messages) m.text], ['from the phone', 'from the desktop']);
    desktop.dispose();
    phone.dispose();
    await kairo.server.close(force: true);
  });

  test('works over the local socket', () async {
    final dir = await Directory.systemTemp.createTemp('k');
    final kairo = FakeKairo();
    await kairo.start(InternetAddress('${dir.path}/s', type: InternetAddressType.unix), 0);
    final model = Model(Api.local('${dir.path}/s'));
    await until(() => model.sessions.length == 10 && model.error == null);
    model.dispose();
    await kairo.server.close(force: true);
    await dir.delete(recursive: true);
  });

  test('a removed device is told to pair again', () async {
    final kairo = FakeKairo();
    await kairo.start(InternetAddress.loopbackIPv4, 0);
    final unpaired = Completer<void>();
    final model = Model(Api.remote('127.0.0.1:${kairo.server.port}', 'revoked'), onUnpaired: unpaired.complete);
    await unpaired.future.timeout(const Duration(seconds: 3));
    model.dispose();
    await kairo.server.close(force: true);
  });
}
