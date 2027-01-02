import 'dart:io';

import 'package:file_selector/file_selector.dart' show openFiles;
import 'package:material_ui/material_ui.dart';

import 'api.dart';
import 'device.dart';
import 'main.dart';
import 'messages.dart';
import 'model.dart';
import 'sidebar.dart';
import 'theme.dart';
import 'today.dart';

const _ways = {'from_phone': 'Phone to laptop', 'to_phone': 'Laptop to phone', 'laptop': 'Added on the laptop'};
const _states = {'running': 'Running', 'done': 'Done', 'failed': 'Failed', 'denied': 'You said no', 'blocked': 'Blocked for safety', 'stopped': 'Stopped'};

String _when(Object? text) {
  final t = DateTime.parse(text as String).toLocal(), now = DateTime.now();
  return t.year == now.year && t.month == now.month && t.day == now.day ? clock(t) : '${t.day} ${months[t.month - 1].substring(0, 3)}, ${clock(t)}';
}

/// What is running now, and every file and command that went through Kairo.
class ActivityPage extends StatelessWidget {
  const ActivityPage({super.key, required this.model});
  final Model model;

  String _chat(String id) {
    final s = model.sessions.where((s) => s.id == id).firstOrNull;
    return s == null ? 'Unknown chat' : titleOf(s);
  }

  Future<void> _send() async {
    for (final f in await openFiles()) {
      if (!await attempt(() => model.api.call('POST', '/api/send', {'path': f.path}, const Duration(minutes: 10)))) return;
      say('Sent ${f.name} to your phone');
    }
  }

  Widget _open(String session) => model.sessions.any((s) => s.id == session)
      ? TextButton(onPressed: () => attempt(() => model.show(session)), child: const Text('Open chat'))
      : const SizedBox();

  @override
  Widget build(BuildContext context) {
    final log = model.activity;
    if (log == null) return const Center(child: CircularProgressIndicator());
    final colors = Theme.of(context).colorScheme;
    final files = (log['files'] as List).cast<Json>(), commands = (log['commands'] as List).cast<Json>();
    final jobs = (log['jobs'] as List? ?? []).cast<Json>();
    final live = commands.where((c) => c['status'] == 'running').toList();
    final working = {
      for (final s in model.sessions)
        if (s.running) s.id,
      for (final c in live) c['session'] as String,
    };
    Color state(String s) => switch (s) {
      'running' => colors.primary,
      'failed' || 'blocked' => colors.error,
      _ => colors.onSurfaceVariant,
    };
    return PageBody(
      title: 'Activity',
      children: [
        Section(
          'Running now',
          note: working.isEmpty ? '' : '${working.length}',
          children: [
            if (working.isEmpty) quiet(context, 'Nothing is running.'),
            for (final id in working)
              Line(
                lead: const Padding(padding: EdgeInsets.only(right: 10, top: 1), child: WorkingOrb()),
                title: _chat(id),
                detail: live.where((c) => c['session'] == id).map((c) => (c['about'] ?? '') == '' ? c['text'] : c['about']).join('\n'),
                trailing: _open(id),
              ),
          ],
        ),
        Section(
          'Scheduled',
          note: jobs.isEmpty ? '' : '${jobs.length}',
          children: [
            if (jobs.isEmpty) quiet(context, 'Nothing is waiting. Ask in a chat, for example "check my build every 10 minutes".'),
            for (final j in jobs)
              _Fold(
                key: ValueKey('job ${j['id']}'),
                icon: j['status'] == 'failed' ? Icons.error_outline : Icons.schedule,
                title: j['title'],
                state: j['status'] == 'failed' ? 'Failed' : '',
                stateColor: colors.error,
                detail: [
                  if (j['status'] == 'failed')
                    '${_when(j['at'])}. ${j['problem']}'
                  else ...[
                    j['status'] == 'running' ? 'Running now' : 'Next run ${_when(j['at'])}',
                    if (j['repeats'] == true) 'repeats until finished',
                    if (j['session'] != '') 'in ${_chat(j['session'])}',
                  ],
                ].join(', '),
                body: SelectableText(j['text'], style: TextStyle(fontSize: 13, height: 1.5, color: colors.onSurfaceVariant)),
                actions: [
                  _open(j['session']),
                  if (j['status'] != 'failed')
                    TextButton(
                      style: TextButton.styleFrom(foregroundColor: colors.error),
                      onPressed: () => attempt(() => model.api.call('DELETE', '/api/jobs/${j['id']}')),
                      child: const Text('Cancel job'),
                    ),
                ],
              ),
          ],
        ),
        Section(
          'Files',
          note: files.isEmpty ? '' : 'Last ${files.length}',
          actions: [if (Platform.isLinux) TextButton(onPressed: _send, child: const Text('Send to phone'))],
          children: [
            if (files.isEmpty) quiet(context, 'Files you attach, and files Kairo sends to your phone, are listed here.'),
            for (final f in files)
              Line(
                lead: Padding(
                  padding: const EdgeInsets.only(right: 12, top: 2),
                  child: Icon(fileIcon(f['kind']), size: 18, color: colors.onSurfaceVariant),
                ),
                title: f['name'],
                detail: [
                  _ways[f['way']],
                  fileSize(f['size']),
                  _when(f['at']),
                  if (f['opened'] != null) 'downloaded on the phone ${_when(f['opened'])}',
                  if (f['gone'] == true) 'no longer kept',
                  if (f['session'] != '') 'in ${_chat(f['session'])}',
                ].join(', '),
                trailing: Row(
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    _open(f['session']),
                    if (f['gone'] != true)
                      IconButton(
                        tooltip: '${Platform.isAndroid ? 'Download' : 'Open'} ${f['name']}',
                        onPressed: () => attempt(() => openFile(model.api, FileInfo(f))),
                        icon: Icon(Platform.isAndroid ? Icons.download_outlined : Icons.open_in_new, size: 18),
                      ),
                  ],
                ),
              ),
          ],
        ),
        Section(
          'Commands',
          note: commands.isEmpty ? '' : 'Last ${commands.length}',
          actions: [TextButton(onPressed: () => attempt(() => model.showPage('commands')), child: const Text('See all commands'))],
          children: [
            if (commands.isEmpty) quiet(context, 'What Kairo runs on your laptop is listed here in plain words. Tap a row for the exact command.'),
            for (final c in commands)
              _Fold(
                key: ValueKey('command ${c['at']} ${c['text']}'),
                icon: Icons.terminal,
                title: (c['about'] ?? '') == '' ? (c['text'] as String).split('\n').first : c['about'],
                code: (c['about'] ?? '') == '', // older ones have no explanation
                state: _states[c['status']] ?? c['status'],
                stateColor: state(c['status']),
                detail: '${_when(c['at'])}, in ${_chat(c['session'])}',
                body: Container(
                  width: double.infinity,
                  padding: const EdgeInsets.all(12),
                  decoration: BoxDecoration(color: colors.surfaceContainerHighest, borderRadius: BorderRadius.circular(8)),
                  child: SelectableText(c['text'], style: mono),
                ),
                actions: [_open(c['session'])],
              ),
          ],
        ),
      ],
    );
  }
}

/// One row in plain words. A tap shows the rest.
class _Fold extends StatelessWidget {
  const _Fold({
    super.key,
    required this.icon,
    required this.title,
    this.code = false,
    this.state = '',
    this.stateColor,
    required this.detail,
    required this.body,
    required this.actions,
  });
  final IconData icon;
  final String title, state, detail;
  final bool code;
  final Color? stateColor;
  final Widget body;
  final List<Widget> actions;

  @override
  Widget build(BuildContext context) {
    final quiet = Theme.of(context).colorScheme.onSurfaceVariant;
    return Material(
      type: MaterialType.transparency, // shows the tap effect on the card
      child: ExpansionTile(
        shape: const Border(),
        tilePadding: const EdgeInsets.only(right: 10),
        childrenPadding: const EdgeInsets.only(left: 30, right: 10),
        expandedCrossAxisAlignment: CrossAxisAlignment.start,
        controlAffinity: ListTileControlAffinity.trailing,
        title: Row(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Padding(
              padding: const EdgeInsets.only(top: 2),
              child: Icon(icon, size: 18, color: quiet),
            ),
            const SizedBox(width: 12),
            Expanded(
              child: Text(
                title,
                maxLines: code ? 1 : null,
                overflow: code ? TextOverflow.ellipsis : null,
                style: code ? mono : const TextStyle(fontSize: 15, height: 1.4),
              ),
            ),
          ],
        ),
        subtitle: Padding(
          padding: const EdgeInsets.only(left: 30),
          child: Text.rich(
            TextSpan(
              style: TextStyle(fontSize: 13, height: 1.5, color: quiet),
              children: [
                if (state != '')
                  TextSpan(
                    text: '$state, ',
                    style: TextStyle(fontWeight: FontWeight.w600, color: stateColor),
                  ),
                TextSpan(text: detail),
              ],
            ),
          ),
        ),
        children: [
          body,
          Align(
            alignment: Alignment.centerRight,
            child: Wrap(children: actions),
          ),
        ],
      ),
    );
  }
}

/// Everything Kairo can do, and its terminal commands. The list comes from Kairo.
class CommandsPage extends StatelessWidget {
  const CommandsPage({super.key, required this.model});
  final Model model;

  @override
  Widget build(BuildContext context) {
    final all = model.commands;
    if (all == null) return const Center(child: CircularProgressIndicator());
    final can = (all['can'] as List).cast<Json>(), terminal = (all['terminal'] as List).cast<Json>();
    final colors = Theme.of(context).colorScheme;
    String words(String name) => name[0].toUpperCase() + name.substring(1).replaceAll('_', ' ');
    return PageBody(
      title: 'Commands',
      children: [
        Section(
          'In a chat',
          note: '${can.length}',
          children: [
            quiet(context, 'Ask in your own words. Kairo picks what it needs and asks before risky steps, unless it has learned that you always say yes.'),
            for (final c in can)
              Line(
                lead: const SizedBox(),
                title: words(c['name']),
                detail: c['about'],
                trailing: c['asks'] == true
                    ? Padding(
                        padding: const EdgeInsets.only(left: 12, right: 10),
                        child: Text('May ask first', style: TextStyle(fontSize: 12, color: colors.onSurfaceVariant)),
                      )
                    : null,
              ),
          ],
        ),
        Section(
          'In the laptop\'s terminal',
          note: '${terminal.length}',
          children: [
            for (final c in terminal)
              Padding(
                padding: const EdgeInsets.symmetric(vertical: 6),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    SelectableText(c['name'], style: mono),
                    Text(c['about'], style: TextStyle(fontSize: 13, height: 1.5, color: colors.onSurfaceVariant)),
                  ],
                ),
              ),
          ],
        ),
      ],
    );
  }
}

/// What Kairo learned from feedback and chats, for the owner to correct.
class LearnedPage extends StatelessWidget {
  const LearnedPage({super.key, required this.model});
  final Model model;

  Future<void> _edit(BuildContext context, Json m) async {
    final text = await askText(context, 'Change', m['text'], 'Save', lines: 4);
    if (text != null) await attempt(() => model.api.call('PATCH', '/api/memories/${m['id']}', {'text': text}));
  }

  Widget _list(BuildContext context, String title, String empty, List<Json> list) => Section(
    title,
    note: list.isEmpty ? '' : '${list.length}',
    children: [
      if (list.isEmpty) quiet(context, empty),
      for (final m in list)
        Line(
          lead: const SizedBox(),
          title: m['text'],
          trailing: Row(
            mainAxisSize: MainAxisSize.min,
            children: [
              IconButton(tooltip: 'Change', onPressed: () => _edit(context, m), icon: const Icon(Icons.edit_outlined, size: 18)),
              IconButton(
                tooltip: 'Forget',
                onPressed: () => attempt(() => model.api.call('DELETE', '/api/memories/${m['id']}')),
                icon: const Icon(Icons.delete_outline, size: 18),
              ),
            ],
          ),
        ),
    ],
  );

  @override
  Widget build(BuildContext context) {
    final all = model.learned?.cast<Json>();
    if (all == null) return const Center(child: CircularProgressIndicator());
    return PageBody(
      title: 'What ${model.name} learned',
      children: [
        _list(context, 'Your preferences', 'Rate a reply with the thumbs under it, and what I learn from it appears here.', [
          for (final m in all)
            if (m['kind'] == 'rule') m,
        ]),
        _list(context, 'About you', 'Nothing yet.', [
          for (final m in all)
            if (m['kind'] != 'rule' && m['kind'] != 'allowed') m,
        ]),
        Section(
          'Always allowed',
          children: [
            if (!all.any((m) => m['kind'] == 'allowed')) quiet(context, 'Programs you allow with "Always allow" appear here. They run without asking when you ask for something in a chat.'),
            for (final m in all)
              if (m['kind'] == 'allowed')
                Line(
                  lead: const SizedBox(),
                  title: m['text'],
                  trailing: TextButton(
                    onPressed: () => attempt(() => model.api.call('POST', '/api/disallow', {'program': m['text']})),
                    child: const Text('Ask again'),
                  ),
                ),
          ],
        ),
      ],
    );
  }
}

class PageBody extends StatelessWidget {
  const PageBody({super.key, required this.title, required this.children});
  final String title;
  final List<Widget> children;

  @override
  Widget build(BuildContext context) => SingleChildScrollView(
    padding: const EdgeInsets.fromLTRB(20, 4, 20, 32),
    child: Center(
      child: ConstrainedBox(
        constraints: const BoxConstraints(maxWidth: 820),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Text(title, style: const TextStyle(fontFamily: serif, fontSize: 30, height: 1.2)),
            const SizedBox(height: 20),
            ...children,
          ],
        ),
      ),
    ),
  );
}
