import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:kairo_app/api.dart';
import 'package:kairo_app/home.dart';
import 'package:kairo_app/main.dart';
import 'package:kairo_app/model.dart';
import 'package:kairo_app/theme.dart';

class FakeApi implements Api {
  final sent = <String>[];
  bool asking = true;

  @override
  Stream<Map<String, dynamic>> events() async* {
    yield {'kind': 'hello'};
    await Future.delayed(const Duration(days: 1));
  }

  @override
  Future<dynamic> call(String method, String path, [Object? body]) async {
    if (method == 'POST') {
      sent.add('$path $body');
      if (path.startsWith('/api/approvals')) asking = false;
      return path == '/api/sessions' ? {'id': 's9'} : null;
    }
    if (path.contains('/messages')) {
      return path.endsWith('after=0')
          ? [
              {'id': 1, 'role': 'user', 'text': 'Sort my files'},
              {'id': 2, 'role': 'step', 'text': 'list dir…'},
              {'id': 3, 'role': 'assistant', 'text': '**Done**, see `a.txt`'},
            ]
          : [];
    }
    return {
      'name': 'Kairo',
      'owner': 'Aadesh Kumar',
      'sessions': [
        for (var i = 0; i < 10; i++) {'id': 's$i', 'title': 'Session $i', 'engine': 'auto', 'updated': '2026-12-31T10:00:00Z', 'running': i == 3},
      ],
      'approvals': [
        if (asking) {'id': 'a1', 'session': 's3', 'question': 'May I run this?\nzip -r files.zip ~/Files', 'reason': ''},
      ],
    };
  }

  @override
  void close() {}
}

void main() {
  for (final (name, size) in [('desktop', const Size(1280, 800)), ('phone', const Size(390, 800))]) {
    testWidgets('open a session, approve and send on $name', (tester) async {
      tester.view.physicalSize = size;
      tester.view.devicePixelRatio = 1;
      addTearDown(tester.view.reset);
      final api = FakeApi();
      final model = Model(api);
      await tester.pumpWidget(MaterialApp(theme: kairoTheme(Brightness.light), darkTheme: kairoTheme(Brightness.dark), scaffoldMessengerKey: messenger, home: Home(model: model)));
      await tester.pump();
      expect(find.textContaining(', Aadesh'), findsOneWidget);
      expect(find.text('zip -r files.zip ~/Files'), findsOneWidget);

      Future<void> openChat(String title) async {
        if (name == 'phone') {
          await tester.tap(find.byTooltip('Chats'));
          await tester.pump();
          await tester.pump(const Duration(milliseconds: 400));
        }
        await tester.tap(find.text(title).first);
        await tester.pump();
        await tester.pump(const Duration(milliseconds: 400));
      }

      await openChat('Session 3');
      expect(find.text('list dir…'), findsNothing); // finished steps stay folded
      await tester.tap(find.text('1 step'));
      await tester.pump();
      expect(find.text('list dir…'), findsOneWidget);
      expect(find.text('Done, see a.txt', findRichText: true), findsOneWidget);

      await tester.tap(find.text('Allow'));
      await tester.pump();
      await tester.pump();
      expect(find.text('May I run this?'), findsNothing);

      final input = find.byType(TextField);
      await tester.enterText(input, 'Now zip them');
      await tester.sendKeyDownEvent(LogicalKeyboardKey.shiftLeft);
      await tester.sendKeyEvent(LogicalKeyboardKey.enter);
      await tester.sendKeyUpEvent(LogicalKeyboardKey.shiftLeft);
      expect(api.sent, hasLength(1)); // Shift+Enter does not send
      await tester.enterText(input, 'Now zip them');
      await tester.sendKeyEvent(LogicalKeyboardKey.enter);
      await tester.pump();
      expect(tester.widget<TextField>(input).controller!.text, isEmpty);
      await tester.tap(find.byTooltip('Stop'));
      await tester.pump();

      await openChat('New chat');
      await tester.enterText(input, 'Plan my day');
      await tester.sendKeyEvent(LogicalKeyboardKey.enter);
      await tester.pump();
      expect(api.sent, [
        '/api/approvals/a1 {answer: yes}',
        '/api/sessions/s3/messages {text: Now zip them}',
        '/api/sessions/s3/stop null',
        '/api/sessions null',
        '/api/sessions/s9/messages {text: Plan my day}',
      ]);
      expect(model.openId, 's9');
      model.dispose();
      await tester.pumpWidget(const SizedBox());
      await tester.pump(const Duration(days: 2));
    });
  }
}
