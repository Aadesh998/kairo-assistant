import 'package:file_selector/file_selector.dart';
import 'package:flutter/services.dart';
import 'package:material_ui/material_ui.dart';

import 'activity.dart';
import 'api.dart';
import 'composer.dart';
import 'device.dart';
import 'main.dart';
import 'messages.dart';
import 'model.dart';
import 'preview.dart';
import 'sidebar.dart';
import 'theme.dart';
import 'today.dart';

class Home extends StatefulWidget {
  const Home({super.key, required this.model, this.onUnpair});
  final Model model;
  final VoidCallback? onUnpair;
  @override
  State<Home> createState() => _HomeState();
}

class _HomeState extends State<Home> {
  final scaffold = GlobalKey<ScaffoldState>();
  String engine = 'auto'; // for the next new chat

  Model get model => widget.model;

  Future<bool> _send(String text, List<XFile> files, bool aloud) => attempt(() async {
    final chat = model.openId, busy = model.open?.running ?? false;
    final ids = <int>[];
    for (final f in files) {
      ids.add((await model.api.upload(f.name, await f.length(), f.openRead())).id);
    }
    if (chat != model.openId) throw ApiError(0, 'You opened another chat, so this was not sent.');
    if (chat == null) {
      await model.start(text, engine, files: ids, aloud: aloud);
    } else {
      await model.send(text, files: ids, aloud: aloud);
      if (busy) say('Queued. Kairo will start it after the current request.');
    }
    await dropCopies(files);
  });

  @override
  Widget build(BuildContext context) => ListenableBuilder(
    listenable: model,
    builder: (context, _) {
      final wide = MediaQuery.sizeOf(context).width >= 760;
      final open = model.open;
      final file = model.preview;
      final width = MediaQuery.sizeOf(context).width, beside = width >= 1100;
      final panel = file == null ? null : Preview(file, key: ValueKey(file.id), model: model);
      final chat = SafeArea(
        child: Column(
          children: [
            _Header(model: model, onMenu: wide ? null : () => scaffold.currentState?.openDrawer()),
            Expanded(
              child: model.page != null
                  ? switch (model.page) {
                      'activity' => ActivityPage(model: model),
                      'commands' => CommandsPage(model: model),
                      'learned' => LearnedPage(model: model),
                      _ => TodayPage(model: model),
                    }
                  : model.openId == null
                  ? _Start(model: model, engine: engine, onEngine: (e) => setState(() => engine = e), onSend: _send)
                  : _Conversation(key: ValueKey(model.openId), model: model),
            ),
            if (model.openId != null)
              _Column(
                child: Column(
                  children: [
                    Notices(model: model, session: model.openId),
                    Composer(
                      key: ValueKey('composer ${model.openId}'),
                      hint: 'Reply to ${model.name}…',
                      suggestion: open?.running ?? true ? '' : open!.suggestion,
                      onListen: () => listen(model.api),
                      engine: open?.engine ?? 'auto',
                      onEngine: (e) => attempt(() => model.change(model.openId!, engine: e)),
                      onSend: _send,
                      onStop: open?.running ?? false ? () => attempt(model.stop) : null,
                    ),
                    const SizedBox(height: 16),
                  ],
                ),
              ),
          ],
        ),
      );
      // Over the chat on a small screen: the chat stays, with what was being typed.
      final page = Row(
        children: [
          Expanded(
            child: Stack(
              children: [
                ExcludeFocus(excluding: panel != null && !beside, child: chat),
                if (panel != null && !beside) Positioned.fill(child: BlockSemantics(child: panel)),
              ],
            ),
          ),
          if (panel != null && beside) ...[const VerticalDivider(width: 1), SizedBox(width: (width - 268) * .45, child: panel)],
        ],
      );
      return AnnotatedRegion(
        value: Theme.of(context).brightness == Brightness.dark ? SystemUiOverlayStyle.light : SystemUiOverlayStyle.dark,
        child: PopScope(
          canPop: model.openId == null && model.page == null && file == null,
          onPopInvokedWithResult: (popped, _) {
            if (!popped) file == null ? model.show(null) : model.look(null);
          },
          child: Scaffold(
            key: scaffold,
            drawer: wide
                ? null
                : Drawer(
                    width: 300,
                    shape: const RoundedRectangleBorder(),
                    child: Sidebar(model: model, onUnpair: widget.onUnpair, onPicked: () => scaffold.currentState?.closeDrawer()),
                  ),
            body: wide
                ? Row(
                    children: [
                      SizedBox(
                        width: 268,
                        child: Sidebar(model: model, onUnpair: widget.onUnpair),
                      ),
                      Expanded(child: page),
                    ],
                  )
                : page,
          ),
        ),
      );
    },
  );
}

/// The reading column everything in the page lines up with.
class _Column extends StatelessWidget {
  const _Column({super.key, required this.child});
  final Widget child;
  @override
  Widget build(BuildContext context) => Center(
    heightFactor: 1,
    child: Container(constraints: const BoxConstraints(maxWidth: 760), padding: const EdgeInsets.symmetric(horizontal: 20), child: child),
  );
}

class _Header extends StatelessWidget {
  const _Header({required this.model, this.onMenu});
  final Model model;
  final VoidCallback? onMenu;

  @override
  Widget build(BuildContext context) {
    final s = model.open;
    return SizedBox(
      height: 56,
      child: Row(
        children: [
          SizedBox(width: onMenu == null ? 16 : 4),
          if (onMenu != null)
            Badge(
              isLabelVisible: model.approvals.any((a) => a.session != model.openId),
              backgroundColor: Theme.of(context).colorScheme.tertiary,
              alignment: const Alignment(.5, -.5),
              child: IconButton(tooltip: 'Chats', onPressed: onMenu, icon: const Icon(Icons.menu)),
            ),
          if (s != null)
            Flexible(
              child: Tooltip(
                message: 'Rename chat',
                child: TextButton.icon(
                  iconAlignment: IconAlignment.end,
                  icon: const Icon(Icons.edit_outlined, size: 15),
                  onPressed: () => renameChat(context, model, s),
                  style: TextButton.styleFrom(foregroundColor: Theme.of(context).colorScheme.onSurface),
                  label: Text(titleOf(s), maxLines: 1, overflow: TextOverflow.ellipsis),
                ),
              ),
            ),
          if (s != null) PinButton(model, s),
          const SizedBox(width: 12),
        ],
      ),
    );
  }
}

class _Start extends StatelessWidget {
  const _Start({required this.model, required this.engine, required this.onEngine, required this.onSend});
  final Model model;
  final String engine;
  final ValueChanged<String> onEngine;
  final Future<bool> Function(String, List<XFile>, bool) onSend;

  @override
  Widget build(BuildContext context) {
    final hour = DateTime.now().hour;
    final time = hour < 5 || hour >= 17
        ? 'evening'
        : hour < 12
        ? 'morning'
        : 'afternoon';
    final owner = model.owner.split(' ').first;
    return Align(
      alignment: const Alignment(0, -.3),
      child: SingleChildScrollView(
        child: _Column(
          child: Column(
            children: [
              Image.asset('assets/orb.png', width: 56, height: 56, excludeFromSemantics: true),
              const SizedBox(height: 18),
              Text(
                owner.isEmpty ? 'Good $time' : 'Good $time, $owner',
                textAlign: TextAlign.center,
                style: const TextStyle(fontFamily: serif, fontSize: 34, height: 1.2, fontWeight: FontWeight.w400),
              ),
              const SizedBox(height: 28),
              Notices(model: model, session: null),
              Composer(
                hint: 'What should ${model.name} do?',
                onListen: () => listen(model.api),
                engine: engine,
                onEngine: onEngine,
                onSend: onSend,
                minLines: 2,
              ),
            ],
          ),
        ),
      ),
    );
  }
}

/// Chats in which Kairo writes the requests itself.
const _scheduled = {'schedule': 'Scheduled instruction', 'routine': 'Daily routine'};

class _Conversation extends StatelessWidget {
  const _Conversation({super.key, required this.model});
  final Model model;

  @override
  Widget build(BuildContext context) {
    final running = model.open?.running ?? false;
    // A run of steps becomes one block.
    final items = <Object>[];
    for (final m in model.messages) {
      if (m.role != 'step') {
        items.add(m);
      } else if (items.lastOrNull case final List<Message> steps) {
        steps.add(m);
      } else {
        items.add([m]);
      }
    }
    if (running && items.lastOrNull is! List<Message>) items.add(<Message>[]);
    return SelectionArea(
      child: ListView.builder(
        reverse: true, // stays at the newest message
        padding: const EdgeInsets.only(bottom: 20),
        itemCount: items.length,
        itemBuilder: (_, i) {
          final at = items.length - 1 - i;
          return _Column(
            key: ValueKey(at), // keeps an opened step list open
            child: SizedBox(
              width: double.infinity,
              child: switch (items[at]) {
                List<Message> steps => Steps(steps, working: running && i == 0),
                final Message m when m.role == 'user' => UserMessage(m, model: model, by: m.reason.isEmpty ? _scheduled[model.openId] : m.reason),
                final Message m => Reply(m, model: model),
                _ => const SizedBox(),
              },
            ),
          );
        },
      ),
    );
  }
}

/// Connection trouble, Claude's limit, and the questions waiting for an answer.
class Notices extends StatelessWidget {
  const Notices({super.key, required this.model, required this.session});
  final Model model;
  final String? session;

  @override
  Widget build(BuildContext context) {
    final colors = Theme.of(context).colorScheme, until = model.claudeLimitedUntil;
    Widget note(String text, Color color) => Padding(
      padding: const EdgeInsets.only(bottom: 10),
      child: Text(
        text,
        textAlign: TextAlign.center,
        style: TextStyle(color: color, fontSize: 13),
      ),
    );
    return Column(
      children: [
        if (model.error != null) note(model.error!, colors.error),
        if (until != null)
          note('Claude\'s limit resets at ${TimeOfDay.fromDateTime(until).format(context)}. Until then, Auto uses Codex.', colors.onSurfaceVariant),
        // Questions without a session (joining a meeting) show everywhere.
        for (final a in model.approvals)
          if (session == null || a.session == session || a.session.isEmpty) _Question(model: model, approval: a),
      ],
    );
  }
}

/// Everything that will happen, with the scrollbar always showing if there is more.
class _Detail extends StatefulWidget {
  const _Detail(this.text, {required this.code});
  final String text;
  final bool code;
  @override
  State<_Detail> createState() => _DetailState();
}

class _DetailState extends State<_Detail> {
  final scroll = ScrollController();

  @override
  void dispose() {
    scroll.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final colors = Theme.of(context).colorScheme;
    // "name: value" lines; the rest of a longer value is indented under it.
    final fields = [
      for (final m in RegExp(r'^([a-z][a-z ]*): (.*(?:\n  .*)*)', multiLine: true).allMatches(widget.text)) (m[1]!, m[2]!.replaceAll('\n  ', '\n')),
    ];
    final plain = widget.code || fields.isEmpty;
    return Scrollbar(
      controller: scroll,
      thumbVisibility: true,
      child: SingleChildScrollView(
        controller: scroll,
        padding: const EdgeInsets.all(12),
        child: SelectionArea(
          child: plain
              ? Text(widget.text, style: TextStyle(fontSize: 13.5, height: 1.5).merge(widget.code ? mono : null))
              : Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    for (final (name, value) in fields) ...[
                      Text(
                        name[0].toUpperCase() + name.substring(1),
                        style: TextStyle(fontSize: 12.5, fontWeight: FontWeight.w600, color: colors.onSurfaceVariant),
                      ),
                      Padding(
                        padding: const EdgeInsets.only(top: 2, bottom: 10),
                        child: Text(readable(value), style: const TextStyle(fontSize: 14.5, height: 1.5)),
                      ),
                    ],
                  ],
                ),
        ),
      ),
    );
  }
}

class _Question extends StatelessWidget {
  const _Question({required this.model, required this.approval});
  final Model model;
  final Approval approval;

  @override
  Widget build(BuildContext context) {
    final colors = Theme.of(context).colorScheme, a = approval;
    final cut = a.question.indexOf('\n');
    final asks = cut < 0 ? a.question : a.question.substring(0, cut), detail = cut < 0 ? '' : a.question.substring(cut + 1);
    void answer(String value) => attempt(() => model.answer(a, value));
    return Container(
      width: double.infinity,
      margin: const EdgeInsets.only(bottom: 10),
      padding: const EdgeInsets.all(16),
      decoration: BoxDecoration(
        color: colors.surfaceContainerHigh,
        borderRadius: BorderRadius.circular(16),
        border: Border.all(color: colors.tertiary),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          if (a.about.isNotEmpty)
            Text(
              'Kairo wants your OK',
              style: TextStyle(fontSize: 13, fontWeight: FontWeight.w600, color: colors.tertiary),
            ),
          Text(a.about.isEmpty ? asks : a.about, style: const TextStyle(fontSize: 15.5, height: 1.45, fontWeight: FontWeight.w600)),
          if (a.reason.isNotEmpty) Text(a.reason[0].toUpperCase() + a.reason.substring(1), style: TextStyle(fontSize: 13, color: colors.onSurfaceVariant)),
          if (a.about.isNotEmpty && detail.isNotEmpty)
            Padding(
              padding: const EdgeInsets.only(top: 12),
              child: Text(
                asks == 'May I run this?' ? 'The exact command, for technical readers' : asks,
                style: TextStyle(fontSize: 12.5, color: colors.onSurfaceVariant),
              ),
            ),
          if (detail.isNotEmpty)
            Container(
              width: double.infinity,
              constraints: BoxConstraints(maxHeight: MediaQuery.sizeOf(context).height * (a.about.isEmpty ? .4 : .22)),
              margin: EdgeInsets.only(top: a.about.isEmpty ? 10 : 6),
              decoration: BoxDecoration(color: colors.surfaceContainerHighest, borderRadius: BorderRadius.circular(8)),
              child: _Detail(detail, code: asks == 'May I run this?'),
            ),
          const SizedBox(height: 14),
          Wrap(
            spacing: 8,
            runSpacing: 8,
            children: [
              FilledButton(onPressed: () => answer('yes'), child: const Text('Allow')),
              if (a.always.isNotEmpty) FilledButton.tonal(onPressed: () => answer('always'), child: Text(a.always, maxLines: 3)),
              OutlinedButton(onPressed: () => answer('no'), child: const Text('Deny')),
              TextButton(onPressed: () => answer('later'), child: const Text('Not now')),
            ],
          ),
        ],
      ),
    );
  }
}
