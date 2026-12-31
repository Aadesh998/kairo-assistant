import 'package:flutter/services.dart';
import 'package:material_ui/material_ui.dart';
import 'package:url_launcher/url_launcher.dart';

import 'main.dart';
import 'messages.dart';
import 'model.dart';
import 'theme.dart';

typedef Json = Map<String, dynamic>;

const months = ['January', 'February', 'March', 'April', 'May', 'June', 'July', 'August', 'September', 'October', 'November', 'December'];
const _days = ['Monday', 'Tuesday', 'Wednesday', 'Thursday', 'Friday', 'Saturday', 'Sunday'];

String two(int n) => '$n'.padLeft(2, '0');
String clock(DateTime t) => '${two(t.hour)}:${two(t.minute)}';
String _date(DateTime t) => '${t.year}-${two(t.month)}-${two(t.day)}';
DateTime _time(Object? text) => DateTime.parse(text as String).toLocal();
String _dayName(DateTime t) => '${_days[t.weekday - 1]}, ${t.day} ${months[t.month - 1]}';

/// The owner's day: meetings, to-dos, mail, health and the daily report.
class TodayPage extends StatelessWidget {
  const TodayPage({super.key, required this.model});
  final Model model;

  @override
  Widget build(BuildContext context) {
    final day = model.day;
    if (day == null) return const Center(child: CircularProgressIndicator());
    final work = [_Meetings(day), _Tasks(model, day), _Report(model)];
    final life = [_Health(model, day), _Mails(model, day)];
    return LayoutBuilder(
      builder: (context, box) => SingleChildScrollView(
        padding: const EdgeInsets.fromLTRB(20, 4, 20, 32),
        child: Center(
          child: ConstrainedBox(
            constraints: const BoxConstraints(maxWidth: 1120),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(_dayName(DateTime.now()), style: const TextStyle(fontFamily: serif, fontSize: 30, height: 1.2)),
                const SizedBox(height: 20),
                if (box.maxWidth >= 860)
                  Row(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Expanded(child: Column(children: work)),
                      const SizedBox(width: 20),
                      Expanded(child: Column(children: life)),
                    ],
                  )
                else ...[
                  work[0],
                  work[1],
                  life[0],
                  life[1],
                  work[2],
                ],
              ],
            ),
          ),
        ),
      ),
    );
  }
}

class Section extends StatelessWidget {
  const Section(this.title, {super.key, this.note = '', this.actions = const [], required this.children});
  final String title, note;
  final List<Widget> actions, children;

  @override
  Widget build(BuildContext context) {
    final colors = Theme.of(context).colorScheme;
    return Container(
      width: double.infinity,
      margin: const EdgeInsets.only(bottom: 20),
      padding: const EdgeInsets.fromLTRB(18, 8, 8, 14),
      decoration: BoxDecoration(
        color: colors.surfaceContainerHigh,
        borderRadius: BorderRadius.circular(16),
        border: Border.all(color: colors.outlineVariant),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          SizedBox(
            height: 44,
            child: Row(
              children: [
                Expanded(
                  child: Row(
                    children: [
                      Flexible(
                        flex: 3,
                        child: Semantics(
                          header: true,
                          child: Text(
                            title,
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                            style: const TextStyle(fontSize: 16, fontWeight: FontWeight.w600),
                          ),
                        ),
                      ),
                      const SizedBox(width: 10),
                      Flexible(
                        flex: 2,
                        child: Text(
                          note,
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          style: TextStyle(fontSize: 13, color: colors.onSurfaceVariant),
                        ),
                      ),
                    ],
                  ),
                ),
                ...actions,
              ],
            ),
          ),
          ...children,
        ],
      ),
    );
  }
}

Widget quiet(BuildContext context, String text) => Padding(
  padding: const EdgeInsets.only(top: 4, bottom: 6, right: 10),
  child: Text(text, style: TextStyle(height: 1.5, color: Theme.of(context).colorScheme.onSurfaceVariant)),
);

/// A time or label on the left, a title and a smaller line beside it.
class Line extends StatelessWidget {
  const Line({super.key, required this.lead, required this.title, this.detail = '', this.trailing, this.below, this.faded = false, this.struck = false});
  final Widget lead;
  final String title, detail;
  final Widget? trailing, below;
  final bool faded, struck;

  @override
  Widget build(BuildContext context) {
    final colors = Theme.of(context).colorScheme;
    return Padding(
      padding: const EdgeInsets.symmetric(vertical: 5),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          lead,
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(
                  title,
                  style: TextStyle(
                    fontSize: 15,
                    height: 1.4,
                    color: faded ? colors.onSurfaceVariant : null,
                    decoration: struck ? TextDecoration.lineThrough : null,
                  ),
                ),
                if (detail.isNotEmpty) Text(detail, style: TextStyle(fontSize: 13, height: 1.45, color: colors.onSurfaceVariant)),
                ?below,
              ],
            ),
          ),
          ?trailing,
        ],
      ),
    );
  }
}

class _Meetings extends StatelessWidget {
  const _Meetings(this.day);
  final Json day;

  @override
  Widget build(BuildContext context) {
    final now = DateTime.now();
    final events = (day['events'] as List).cast<Json>();
    return Section(
      'Meetings',
      note: events.isEmpty ? '' : '${events.length}',
      children: [
        if (events.isEmpty) quiet(context, day['calendar_on'] ? 'Nothing on your calendar today.' : 'Calendar is off. Turn it on in ~/.kairo/config.yaml.'),
        for (final e in events)
          Line(
            lead: SizedBox(
              width: 64,
              child: Text(e['all_day'] ? 'All day' : clock(_time(e['start'])), style: const TextStyle(fontSize: 14, height: 1.5, fontWeight: FontWeight.w600)),
            ),
            title: e['title'],
            detail: [if (!e['all_day']) 'Until ${clock(_time(e['end']))}', if (e['location'] != '') e['location']].join(', '),
            faded: _time(e['end']).isBefore(now),
            trailing: e['link'] == '' || _time(e['end']).isBefore(now)
                ? null
                : TextButton(
                    onPressed: () => attempt(() => launchUrl(Uri.parse(e['link']), mode: LaunchMode.externalApplication)),
                    child: const Text('Open'),
                  ),
          ),
      ],
    );
  }
}

class _Tasks extends StatefulWidget {
  const _Tasks(this.model, this.day);
  final Model model;
  final Json day;
  @override
  State<_Tasks> createState() => _TasksState();
}

class _TasksState extends State<_Tasks> {
  final title = TextEditingController();
  DateTime? due;

  @override
  void dispose() {
    title.dispose();
    super.dispose();
  }

  Future<void> _pick() async {
    final now = DateTime.now();
    final date = await showDatePicker(context: context, initialDate: due ?? now, firstDate: now, lastDate: now.add(const Duration(days: 730)));
    if (date == null || !mounted) return;
    final time = await showTimePicker(context: context, initialTime: TimeOfDay.fromDateTime(due ?? now.add(const Duration(hours: 1))));
    if (time != null) setState(() => due = DateTime(date.year, date.month, date.day, time.hour, time.minute));
  }

  Future<void> _add() async {
    final text = title.text.trim();
    if (text.isEmpty) return;
    final at = due;
    if (await attempt(() => widget.model.edit('POST', '/api/tasks', {'title': text, 'due': at == null ? '' : '${_date(at)} ${clock(at)}'}))) {
      title.clear();
      if (mounted) setState(() => due = null);
    }
  }

  String _due(Json t) {
    if (t['due'] == null) return t['mail'] ? 'From your mail' : '';
    final at = _time(t['due']), now = DateTime.now();
    final when = _date(at) == _date(now) ? 'Today ${clock(at)}' : '${at.day} ${months[at.month - 1]}, ${clock(at)}';
    return [if (!t['done'] && at.isBefore(now)) 'Overdue: $when' else when, if (t['mail']) 'from your mail'].join(', ');
  }

  @override
  Widget build(BuildContext context) {
    final colors = Theme.of(context).colorScheme;
    final tasks = (widget.day['tasks'] as List).cast<Json>();
    final done = tasks.where((t) => t['done']).length;
    return Section(
      'To-do',
      note: tasks.isEmpty ? '' : '$done of ${tasks.length} done',
      children: [
        for (final t in tasks)
          Line(
            lead: Padding(
              padding: const EdgeInsets.only(right: 12),
              child: SizedBox.square(
                dimension: 22,
                child: Checkbox(
                  value: t['done'],
                  semanticLabel: t['title'],
                  onChanged: (v) => attempt(() => widget.model.edit('PATCH', '/api/tasks/${t['id']}', {'done': v})),
                ),
              ),
            ),
            title: t['title'],
            detail: _due(t),
            faded: t['done'],
            struck: t['done'],
          ),
        if (tasks.isEmpty) quiet(context, 'Nothing to do. Add a task below, or ask Kairo to remind you of something.'),
        Row(
          children: [
            Expanded(
              child: TextField(
                controller: title,
                onSubmitted: (_) => _add(),
                decoration: InputDecoration(
                  hintText: 'Add a task',
                  helperText: due == null ? null : 'Reminds you ${due!.day} ${months[due!.month - 1]} at ${clock(due!)}',
                  border: InputBorder.none,
                  hintStyle: TextStyle(color: colors.onSurfaceVariant),
                ),
              ),
            ),
            IconButton(
              tooltip: 'Set a time',
              onPressed: _pick,
              icon: Icon(Icons.schedule, size: 20, color: due == null ? null : colors.primary),
            ),
            IconButton(tooltip: 'Add task', onPressed: _add, icon: const Icon(Icons.add, size: 22)),
          ],
        ),
      ],
    );
  }
}

class _Health extends StatelessWidget {
  const _Health(this.model, this.day);
  final Model model;
  final Json day;

  Future<void> _edit(BuildContext context, [Json? h]) async {
    final title = TextEditingController(text: h?['title']);
    final note = TextEditingController(text: h?['note']);
    final times = TextEditingController(text: (h?['times'] as List?)?.join(', '));
    var on = h?['on'] ?? true;
    final action = await showDialog<String>(
      context: context,
      builder: (context) => StatefulBuilder(
        builder: (context, update) => AlertDialog(
          title: Text(h == null ? 'New reminder' : 'Change reminder'),
          content: SingleChildScrollView(
            child: Column(
              mainAxisSize: MainAxisSize.min,
              children: [
                TextField(
                  controller: title,
                  autofocus: h == null,
                  decoration: const InputDecoration(labelText: 'What'),
                ),
                TextField(
                  controller: note,
                  maxLines: null,
                  decoration: const InputDecoration(labelText: 'Message'),
                ),
                TextField(
                  controller: times,
                  decoration: const InputDecoration(labelText: 'Times', helperText: 'For example 08:00, 13:30'),
                ),
                const SizedBox(height: 8),
                SwitchListTile(contentPadding: EdgeInsets.zero, title: const Text('Remind me'), value: on, onChanged: (v) => update(() => on = v)),
              ],
            ),
          ),
          actions: [
            if (h != null) TextButton(onPressed: () => Navigator.pop(context, 'delete'), child: const Text('Delete')),
            TextButton(onPressed: () => Navigator.pop(context), child: const Text('Cancel')),
            FilledButton(onPressed: () => Navigator.pop(context, 'save'), child: const Text('Save')),
          ],
        ),
      ),
    );
    if (action == 'delete') await attempt(() => model.edit('DELETE', '/api/habits/${h!['id']}'));
    if (action == 'save') {
      final list = [
        for (final t in times.text.split(','))
          if (t.trim().isNotEmpty) t.trim(),
      ];
      await attempt(() => model.edit('POST', '/api/habits', {'id': h?['id'] ?? 0, 'title': title.text, 'note': note.text, 'times': list, 'on': on}));
    }
  }

  @override
  Widget build(BuildContext context) {
    final colors = Theme.of(context).colorScheme;
    final habits = (day['habits'] as List).cast<Json>();
    final active = habits.where((h) => h['on']);
    final all = active.fold(0, (n, h) => n + (h['times'] as List).length);
    final done = active.fold(0, (n, h) => n + (h['times'] as List).where((h['done'] as List).contains).length);
    return Section(
      'Health',
      note: all == 0 ? '' : '$done of $all done',
      actions: [IconButton(tooltip: 'Add a health reminder', onPressed: () => _edit(context), icon: const Icon(Icons.add, size: 22))],
      children: [
        if (habits.isEmpty) ...[
          quiet(
            context,
            'Get a message when it is time to drink water, eat, stretch, exercise, care for your skin and sleep. Start with a general plan and change any time or message.',
          ),
          Padding(
            padding: const EdgeInsets.only(top: 6),
            child: FilledButton(onPressed: () => attempt(() => model.edit('POST', '/api/habits/starter')), child: const Text('Start with a daily plan')),
          ),
        ],
        for (final h in habits)
          Line(
            lead: const SizedBox(),
            title: h['title'],
            detail: h['on'] ? h['note'] : 'Paused',
            faded: !h['on'],
            trailing: IconButton(tooltip: 'Change ${h['title']}', onPressed: () => _edit(context, h), icon: const Icon(Icons.more_vert, size: 18)),
            below: !h['on']
                ? null
                : Wrap(
                    spacing: 8,
                    children: [
                      for (final String time in h['times'])
                        FilterChip(
                          label: Text(time),
                          selected: (h['done'] as List).contains(time),
                          tooltip: '${h['title']} at $time',
                          labelStyle: TextStyle(fontSize: 12.5, color: colors.onSurface),
                          checkmarkColor: colors.primary,
                          selectedColor: colors.primary.withValues(alpha: .18),
                          visualDensity: VisualDensity.compact,
                          onSelected: (v) => attempt(() => model.edit('POST', '/api/habits/${h['id']}/done', {'time': time, 'done': v})),
                        ),
                    ],
                  ),
          ),
      ],
    );
  }
}

class _Mails extends StatelessWidget {
  const _Mails(this.model, this.day);
  final Model model;
  final Json day;

  @override
  Widget build(BuildContext context) {
    final colors = Theme.of(context).colorScheme;
    final mails = (day['mails'] as List).cast<Json>();
    bool top(Json m) => m['importance'] == 'urgent' || m['action'];
    final groups = {
      'Needs you': mails.where(top),
      'Important': mails.where((m) => !top(m) && m['importance'] == 'important'),
      'Can wait': mails.where((m) => !top(m) && m['importance'] != 'important'),
    };
    return Section(
      'Mail',
      note: mails.isEmpty ? '' : 'Last 3 days',
      children: [
        if (mails.isEmpty)
          quiet(context, day['mail_on'] ? 'No new mail. Newsletters and promotions are left out.' : 'Mail sorting is off. Turn it on in ~/.kairo/config.yaml.'),
        for (final MapEntry(key: name, value: list) in groups.entries)
          if (list.isNotEmpty) ...[
            Padding(
              padding: const EdgeInsets.only(top: 8, bottom: 2),
              child: Text(
                name,
                style: TextStyle(fontSize: 13, fontWeight: FontWeight.w600, color: name == 'Needs you' ? colors.tertiary : colors.onSurfaceVariant),
              ),
            ),
            for (final m in list)
              Line(
                lead: const SizedBox(),
                title: m['subject'],
                detail: [(m['from'] as String).split(' <').first, if (m['summary'] != '' && m['summary'] != m['subject']) m['summary']].join(': '),
                trailing: IconButton(
                  tooltip: 'Add to to-do',
                  onPressed: () async {
                    if (await attempt(() => model.edit('POST', '/api/tasks', {'title': m['subject'], 'due': ''}))) say('Added to your to-do list');
                  },
                  icon: const Icon(Icons.add_task, size: 18),
                ),
              ),
          ],
      ],
    );
  }
}

/// A draft the owner checks, edits and shares. Kairo never sends it to anyone.
class _Report extends StatefulWidget {
  const _Report(this.model);
  final Model model;
  @override
  State<_Report> createState() => _ReportState();
}

class _ReportState extends State<_Report> {
  final edit = TextEditingController();
  DateTime day = DateTime.now();
  String text = '';
  bool editing = false, drafting = false;

  String get path => '/api/report/${_date(day)}';

  @override
  void initState() {
    super.initState();
    _load();
  }

  @override
  void didUpdateWidget(_Report old) {
    super.didUpdateWidget(old);
    if (!editing && !drafting) _load();
  }

  @override
  void dispose() {
    edit.dispose();
    super.dispose();
  }

  Future<void> _load() async {
    final from = path;
    try {
      final j = await widget.model.api.call('GET', from);
      if (mounted && from == path && !editing) setState(() => text = j['text']);
    } catch (_) {} // the page already says when Kairo is out of reach
  }

  void _go(int days) {
    setState(() {
      day = DateTime(day.year, day.month, day.day + days);
      text = '';
      editing = false;
    });
    _load();
  }

  Future<void> _draft() async {
    setState(() => drafting = true);
    await attempt(() async {
      final from = path;
      final j = await widget.model.api.call('POST', '$from/draft', null, const Duration(minutes: 3));
      if (mounted && from == path) setState(() => text = j['text']);
    });
    if (mounted) setState(() => drafting = false);
  }

  Future<void> _save() async {
    if (!await attempt(() => widget.model.api.call('PUT', path, {'text': edit.text}))) return;
    if (mounted) {
      setState(() {
        text = edit.text;
        editing = false;
      });
    }
  }

  @override
  Widget build(BuildContext context) {
    final today = _date(day) == _date(DateTime.now());
    return Section(
      'Daily report',
      note: today ? 'Today' : _dayName(day),
      actions: [
        IconButton(tooltip: 'Day before', onPressed: drafting ? null : () => _go(-1), icon: const Icon(Icons.chevron_left)),
        IconButton(tooltip: 'Day after', onPressed: today || drafting ? null : () => _go(1), icon: const Icon(Icons.chevron_right)),
      ],
      children: [
        if (editing)
          Padding(
            padding: const EdgeInsets.only(right: 10),
            child: TextField(
              controller: edit,
              maxLines: null,
              minLines: 6,
              autofocus: true,
              style: const TextStyle(height: 1.5),
              decoration: const InputDecoration(border: OutlineInputBorder()),
            ),
          )
        else if (text.isEmpty)
          quiet(context, 'Kairo writes a draft from your finished tasks, meetings, commits and chats. You check it and share it yourself.')
        else
          Padding(padding: const EdgeInsets.only(right: 10), child: Formatted(text, small: true)),
        const SizedBox(height: 10),
        Wrap(
          spacing: 8,
          runSpacing: 8,
          children: editing
              ? [
                  FilledButton(onPressed: _save, child: const Text('Save')),
                  TextButton(onPressed: () => setState(() => editing = false), child: const Text('Cancel')),
                ]
              : [
                  if (text.isNotEmpty)
                    FilledButton(
                      onPressed: () {
                        Clipboard.setData(ClipboardData(text: text));
                        say('Report copied. Paste it where your team can see it.');
                      },
                      child: const Text('Copy to share'),
                    ),
                  OutlinedButton(
                    onPressed: drafting ? null : _draft,
                    child: Text(
                      drafting
                          ? 'Writing…'
                          : text.isEmpty
                          ? 'Write draft'
                          : 'Write again',
                    ),
                  ),
                  if (!drafting)
                    TextButton(
                      onPressed: () => setState(() {
                        edit.text = text;
                        editing = true;
                      }),
                      child: Text(text.isEmpty ? 'Write it myself' : 'Edit'),
                    ),
                ],
        ),
      ],
    );
  }
}
