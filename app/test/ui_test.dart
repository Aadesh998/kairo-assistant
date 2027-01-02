import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:kairo_app/api.dart';
import 'package:kairo_app/home.dart';
import 'package:kairo_app/main.dart';
import 'package:kairo_app/messages.dart';
import 'package:kairo_app/model.dart';
import 'package:kairo_app/theme.dart';

class FakeApi implements Api {
  final sent = <String>[];
  bool asking = true;
  int rating = 0;
  bool telegram = false;

  final day = {
    'calendar_on': true,
    'mail_on': true,
    'events': [
      {
        'title': 'Stand-up',
        'start': '2027-01-01T04:30:00Z',
        'end': '2099-01-01T05:00:00Z',
        'all_day': false,
        'link': 'https://meet.google.com/x',
        'location': '',
      },
    ],
    'tasks': [
      {'id': 7, 'title': 'Pay the hosting bill', 'done': false, 'mail': true, 'due': '2027-01-01T12:30:00Z'},
      {'id': 8, 'title': 'Review PR', 'done': true, 'mail': false},
    ],
    'mails': [
      {
        'from': 'Asha <a@x.in>',
        'subject': 'Contract',
        'summary': 'Wants a signature today.',
        'importance': 'urgent',
        'action': true,
        'at': '2027-01-01T04:00:00Z',
      },
      {'from': 'Bank <b@x.in>', 'subject': 'Statement', 'summary': '', 'importance': 'normal', 'action': false, 'at': '2027-01-01T04:00:00Z'},
    ],
    'habits': [
      {
        'id': 1,
        'title': 'Drink water',
        'note': 'One glass.',
        'times': ['07:30', '11:00', '15:00', '17:00', '19:00'],
        'on': true,
        'done': ['07:30'],
      },
      {
        'id': 2,
        'title': 'Morning skin care',
        'note': 'Gentle cleanser, moisturiser, then sunscreen SPF 30 or higher.',
        'times': ['07:45'],
        'on': true,
        'done': [],
      },
    ],
  };

  @override
  Stream<Map<String, dynamic>> events() async* {
    yield {'kind': 'hello'};
    await Future.delayed(const Duration(days: 1));
  }

  @override
  Future<dynamic> call(String method, String path, [Object? body, Duration? timeout]) async {
    if (path == '/api/today') return day;
    if (path.startsWith('/api/habits') || path.startsWith('/api/tasks')) {
      sent.add('$method $path $body');
      return null;
    }
    if (path == '/api/memories') {
      return [
        {'id': 4, 'kind': 'rule', 'text': 'Keep answers short.'},
        {'id': 5, 'kind': 'fact', 'text': 'Aadesh works at Northlane.'},
        {'kind': 'allowed', 'text': 'systemctl status'},
      ];
    }
    if (path == '/api/files/1/preview') return {'text': '# Bill\nPaid', 'cut': true};
    if (path == '/api/commands') {
      return {
        'can': [
          {'name': 'run_command', 'about': 'Run a bash command on your Linux machine.', 'asks': true},
        ],
        'terminal': [
          {'name': 'kairo send <file>', 'about': 'Send a file to your phone'},
        ],
      };
    }
    if (path == '/api/activity') {
      return {
        'files': [
          {'id': 1, 'at': '2027-01-01T04:00:00Z', 'session': 's3', 'way': 'from_phone', 'name': 'bill.pdf', 'kind': 'pdf', 'size': 2097152},
          {
            'id': 2,
            'at': '2027-01-01T04:10:00Z',
            'session': 's3',
            'way': 'to_phone',
            'name': 'report.png',
            'kind': 'image',
            'size': 40000,
            'opened': '2027-01-01T04:12:00Z',
            'gone': true,
          },
        ],
        'jobs': [
          {'id': 10, 'at': '2027-01-01T06:32:30Z', 'session': 's1', 'title': 'Watch the training build', 'text': 'Monitor the Claude session.', 'repeats': true, 'status': 'pending'},
          {'id': 9, 'at': '2027-01-01T05:00:00Z', 'session': 's1', 'title': 'Watch the upload', 'text': 'Look at it.', 'status': 'failed', 'problem': 'The upload was refused.'},
        ],
        'commands': [
          {'at': '2027-01-01T04:20:00Z', 'session': 's3', 'text': 'zip -r files.zip ~/Files', 'about': 'Pack your files into one.', 'status': 'running'},
          {'at': '2027-01-01T04:15:00Z', 'session': 's1', 'text': 'ls /nowhere', 'status': 'failed', 'ended': '2027-01-01T04:15:01Z'},
        ],
      };
    }
    if (path.endsWith('/feedback')) {
      sent.add('$path $body');
      rating = (body as Map)['rating'];
      return {'learned': rating < 0 ? 'Keep answers short.' : ''};
    }
    if (method == 'PATCH' || method == 'DELETE') {
      sent.add('$method $path $body');
      return null;
    }
    if (path.startsWith('/api/report')) {
      if (method != 'GET') sent.add('$method ${path.split('/').last} $body');
      return {'text': method == 'GET' ? '' : '## Done\n- Shipped it'};
    }
    if (method == 'POST') {
      sent.add('$path $body');
      if (path.startsWith('/api/approvals')) asking = false;
      if (path == '/api/telegram') telegram = (body as Map)['on'];
      return path == '/api/sessions' ? {'id': 's9'} : null;
    }
    if (path.contains('/messages')) {
      return path.endsWith('after=0')
          ? [
              {
                'id': 1,
                'role': 'user',
                'text': 'Sort my files',
                'files': [
                  {'id': 1, 'name': 'bill.pdf', 'kind': 'pdf', 'size': 2097152},
                ],
              },
              {'id': 2, 'role': 'step', 'text': 'list dir…'},
              {'id': 3, 'role': 'assistant', 'text': '**Done**, see `a.txt`', 'rating': rating},
            ]
          : [];
    }
    return {
      'name': 'Kairo',
      'telegram': telegram,
      'owner': 'Aadesh Kumar',
      'sessions': [
        for (final id in ['voice', 'routine', 'telegram']) {'id': id, 'title': id, 'engine': 'auto', 'updated': '2026-12-31T10:00:00Z', 'running': false},
        for (var i = 0; i < 10; i++) {'id': 's$i', 'title': 'Session $i', 'engine': 'auto', 'updated': '2026-12-31T10:00:00Z', 'running': i == 3, 'pinned': i == 5, 'suggestion': i == 1 ? 'Show me the report' : ''},
      ],
      'approvals': [
        if (asking) {'id': 'a1', 'session': 's3', 'about': 'Pack your files into one. This changes nothing else.', 'question': 'May I run this?\nzip -r files.zip ~/Files', 'reason': '', 'always': 'Always allow zip'},
      ],
    };
  }

  @override
  void close() {}

  @override
  dynamic noSuchMethod(Invocation i) => super.noSuchMethod(i);
}

void main() {
  test('a long block becomes paragraphs without losing a word', () {
    final text = 'Send it to all leads now. Skip the ones done at 22:06. ' * 12;
    expect(readable(text), contains('\n\n'));
    expect(readable(text).replaceAll('\n\n', ' '), text);
    expect(readable('short. Text.'), 'short. Text.');
  });

  for (final (name, size) in [('desktop', const Size(1280, 800)), ('phone', const Size(390, 800))]) {
    testWidgets('open a session, approve and send on $name', (tester) async {
      tester.view.physicalSize = size;
      tester.view.devicePixelRatio = 1;
      addTearDown(tester.view.reset);
      final api = FakeApi();
      final model = Model(api);
      await tester.pumpWidget(
        MaterialApp(
          theme: kairoTheme(Brightness.light),
          darkTheme: kairoTheme(Brightness.dark),
          scaffoldMessengerKey: messenger,
          home: Home(model: model),
        ),
      );
      await tester.pump();
      expect(find.textContaining(', Aadesh'), findsOneWidget);
      expect(find.text('Pack your files into one. This changes nothing else.'), findsOneWidget);
      expect(find.text('zip -r files.zip ~/Files'), findsOneWidget);

      Future<void> openChat(String title) async {
        if (name == 'phone') {
          await tester.tap(find.byTooltip('Chats'));
          await tester.pump();
          await tester.pump(const Duration(milliseconds: 400));
        }
        expect(find.text('Daily brief and summary'), findsOneWidget);
        expect(find.text('Voice'), findsNothing);
        expect(find.text('Telegram'), api.telegram ? findsOneWidget : findsNothing);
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

      await tester.enterText(find.byType(TextField), 'half a thought');
      await tester.dragUntilVisible(find.text('bill.pdf, 2.0 MB'), find.byType(ListView).last, const Offset(0, 60));
      await tester.pump();
      await tester.tap(find.text('bill.pdf, 2.0 MB'));
      await tester.pump();
      await tester.pump();
      expect(find.textContaining('Paid'), findsOneWidget);
      expect(find.textContaining('only the beginning'), findsOneWidget);
      if (name == 'desktop') expect(tester.getTopLeft(find.byTooltip('Close preview')).dx, greaterThan(tester.getTopRight(find.byType(TextField)).dx));
      await tester.binding.handlePopRoute(); // the phone's back button closes the file first
      await tester.pump();
      expect(find.byTooltip('Close preview'), findsNothing);
      expect(model.openId, 's3');
      expect(find.text('half a thought'), findsOneWidget);
      await tester.enterText(find.byType(TextField), '');
      await tester.pump();
      await tester.dragUntilVisible(find.byTooltip('Perfect'), find.byType(ListView).last, const Offset(0, -60));
      await tester.pump();
      await tester.tap(find.byTooltip('Perfect'));
      await tester.pump();
      await tester.pump();
      expect(find.byIcon(Icons.thumb_up), findsOneWidget);
      await tester.tap(find.byTooltip('Improve'));
      await tester.pump(const Duration(milliseconds: 300));
      await tester.pump(const Duration(milliseconds: 300));
      await tester.tap(find.text('Too long'));
      await tester.pump();
      await tester.tap(find.text('Teach'));
      await tester.pump(const Duration(milliseconds: 300));
      await tester.pump(const Duration(milliseconds: 300));
      expect(find.byIcon(Icons.thumb_down), findsOneWidget);
      expect(api.sent, ['/api/messages/3/feedback {rating: 1, reason: }', '/api/messages/3/feedback {rating: -1, reason: Too long}']);
      api.sent.clear();
      messenger.currentState!.clearSnackBars();
      await tester.pump(const Duration(seconds: 1));

      expect(find.text('Allow'), findsOneWidget);
      await tester.tap(find.text('Always allow zip'));
      await tester.pump();
      await tester.pump();
      expect(find.textContaining('Pack your files'), findsNothing);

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
        '/api/approvals/a1 {answer: always}',
        '/api/sessions/s3/messages {text: Now zip them, files: []}',
        '/api/sessions/s3/stop null',
        '/api/sessions null',
        '/api/sessions/s9/messages {text: Plan my day, files: []}',
      ]);
      expect(model.openId, 's9');

      api.sent.clear();
      await openChat('Today');
      await tester.pump();
      expect(find.text('1 of 6 done'), findsOneWidget);
      expect(find.text('Needs you'), findsOneWidget);
      Future<void> press(Finder f) async {
        await tester.pump(const Duration(seconds: 1)); // the page scrolls to the text field by itself
        await Scrollable.ensureVisible(tester.element(f), alignment: 0.5);
        await tester.pump();
        await tester.tap(f);
        await tester.pump();
        await tester.pump();
      }

      await press(find.byType(Checkbox).first);
      await press(find.text('11:00'));
      await press(find.byTooltip('Add to to-do').first);
      await tester.enterText(find.widgetWithText(TextField, 'Add a task'), 'Call Rahul');
      await press(find.byTooltip('Add task'));
      await press(find.text('Write draft'));
      expect(find.textContaining('Shipped it', findRichText: true), findsOneWidget);
      expect(api.sent.where((s) => !s.contains('draft')), [
        'PATCH /api/tasks/7 {done: true}',
        'POST /api/habits/1/done {time: 11:00, done: true}',
        'POST /api/tasks {title: Contract, due: }',
        'POST /api/tasks {title: Call Rahul, due: }',
      ]);

      await openChat('Activity');
      await tester.pump();
      expect(find.textContaining('Phone to laptop, 2.0 MB'), findsOneWidget);
      expect(find.textContaining('in Session 1', findRichText: true), findsNWidgets(2)); // a job and a command
      expect(find.textContaining('repeats until finished', findRichText: true), findsOneWidget);
      expect(find.textContaining('The upload was refused.', findRichText: true), findsOneWidget);
      expect(find.text('Pack your files into one.'), findsNWidgets(2)); // running now, and in the log
      expect(find.textContaining('no longer kept', findRichText: true), findsOneWidget);
      expect(find.byTooltip('Open bill.pdf'), findsOneWidget);
      expect(find.byTooltip('Open report.png'), findsNothing);
      api.sent.clear();
      expect(find.text('Monitor the Claude session.'), findsNothing); // only after a tap
      await press(find.text('Watch the training build'));
      await tester.pump(const Duration(milliseconds: 400));
      expect(find.text('Monitor the Claude session.'), findsOneWidget);
      await press(find.text('Cancel job'));
      expect(api.sent, ['DELETE /api/jobs/10 null']);
      await press(find.text('See all commands'));
      expect(find.text('Run command'), findsOneWidget);
      expect(find.text('kairo send <file>'), findsOneWidget);
      if (name == 'phone') await press(find.byTooltip('Chats'));
      await tester.pump(const Duration(milliseconds: 400));
      await press(find.byTooltip('Settings'));
      await tester.pump(const Duration(milliseconds: 400));
      api.sent.clear();
      expect(tester.widget<SwitchListTile>(find.byType(SwitchListTile)).value, isFalse);
      await press(find.byType(SwitchListTile));
      expect(api.sent, ['/api/telegram {on: true}']);
      expect(tester.widget<SwitchListTile>(find.byType(SwitchListTile)).value, isTrue);
      await press(find.text('Done'));
      await tester.pump(const Duration(milliseconds: 400));
      if (name == 'phone') {
        await tester.tapAt(const Offset(360, 400)); // closes the menu
        await tester.pump();
        await tester.pump(const Duration(milliseconds: 400));
      }
      await openChat('Learned');
      await tester.pump();
      expect(find.text('systemctl status'), findsOneWidget);
      await press(find.text('Ask again'));
      expect(api.sent.last, '/api/disallow {program: systemctl status}');
      await tester.pump();
      api.sent.clear();
      await press(find.byTooltip('Forget').first);
      await press(find.byTooltip('Change').first);
      await tester.pump(const Duration(milliseconds: 300));
      await tester.enterText(find.descendant(of: find.byType(AlertDialog), matching: find.byType(TextField)), 'Be brief.');
      await press(find.text('Save'));
      expect(api.sent, ['DELETE /api/memories/4 null', 'PATCH /api/memories/4 {text: Be brief.}']);
      await openChat('Session 3');
      await openChat('Session 1');
      await press(find.byTooltip('Use this suggestion'));
      expect(tester.widget<TextField>(find.byType(TextField)).controller!.text, 'Show me the report');
      expect(find.byTooltip('Use this suggestion'), findsNothing);
      await openChat('Session 3');
      api.sent.clear();
      await press(find.byTooltip('Pin chat').last);
      expect(api.sent, ['PATCH /api/sessions/s3 {pinned: true}']);
      expect(find.text('Pinned'), name == 'phone' ? findsNothing : findsOneWidget); // the phone's menu is closed
      await tester.longPress(find.byTooltip('Rename chat').last);
      await tester.pump(const Duration(seconds: 2));
      model.dispose();
      await tester.pumpWidget(const SizedBox());
      await tester.pump(const Duration(days: 2));
    });
  }
}
