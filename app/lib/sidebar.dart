import 'package:material_ui/material_ui.dart';

import 'api.dart';
import 'main.dart';
import 'model.dart';
import 'settings.dart';

/// Chats that did not start in the app, with names that say what they are.
const placeNames = {
  'telegram': 'Telegram',
  'routine': 'Daily brief and summary',
  'schedule': 'Scheduled jobs',
  'voice': 'Voice',
  'chat': 'Old terminal window',
  'cli': 'Old terminal requests',
  'slack': 'Slack',
  'whatsapp': 'WhatsApp',
};

String titleOf(Session s) => s.title.toLowerCase() == s.id ? placeNames[s.id] ?? s.title : s.title;

/// Asks for a text; null when it was cancelled or left empty.
Future<String?> askText(BuildContext context, String title, String text, String action, {int lines = 1}) async {
  final input = TextEditingController(text: text);
  final out = await showDialog<String>(
    context: context,
    builder: (context) => AlertDialog(
      title: Text(title),
      content: TextField(controller: input, autofocus: true, minLines: 1, maxLines: lines, onSubmitted: lines > 1 ? null : (v) => Navigator.pop(context, v)),
      actions: [
        TextButton(onPressed: () => Navigator.pop(context), child: const Text('Cancel')),
        FilledButton(onPressed: () => Navigator.pop(context, input.text), child: Text(action)),
      ],
    ),
  );
  return out == null || out.trim().isEmpty ? null : out.trim();
}

Future<void> renameChat(BuildContext context, Model model, Session s) async {
  final title = await askText(context, 'Rename chat', titleOf(s), 'Rename');
  if (title != null) await attempt(() => model.change(s.id, title: title));
}

class Sidebar extends StatelessWidget {
  const Sidebar({super.key, required this.model, this.onPicked, this.onUnpair});
  final Model model;
  final VoidCallback? onPicked; // closes the drawer on a phone
  final VoidCallback? onUnpair;

  void _open(String? id) {
    onPicked?.call();
    model.show(id);
  }

  @override
  Widget build(BuildContext context) {
    final colors = Theme.of(context).colorScheme;
    final own = model.sessions.where((s) => !placeNames.containsKey(s.id)), other = model.sessions.where((s) => placeNames.containsKey(s.id));
    return Material(
      color: colors.surfaceContainerLow,
      child: SafeArea(
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Padding(
              padding: const EdgeInsets.fromLTRB(18, 18, 12, 14),
              child: Row(
                children: [
                  Image.asset('assets/orb.png', width: 24, height: 24, excludeFromSemantics: true),
                  const SizedBox(width: 10),
                  Text(
                    model.name,
                    style: const TextStyle(fontFamily: 'SourceSerif4', fontSize: 20, fontWeight: FontWeight.w600),
                  ),
                ],
              ),
            ),
            _Row(
              selected: model.openId == null && model.page == null,
              onTap: () => _open(null),
              child: Row(
                children: [
                  Icon(Icons.add, size: 18, color: colors.primary),
                  const SizedBox(width: 10),
                  const Text('New chat', style: TextStyle(fontWeight: FontWeight.w500)),
                ],
              ),
            ),
            for (final (page, icon, label) in const [
              ('today', Icons.today_outlined, 'Today'),
              ('activity', Icons.swap_vert, 'Activity'),
              ('learned', Icons.lightbulb_outline, 'Learned'),
            ])
              _Row(
                selected: model.page == page,
                onTap: () {
                  onPicked?.call();
                  attempt(() => model.showPage(page));
                },
                child: Row(
                  children: [
                    Icon(icon, size: 18, color: colors.primary),
                    const SizedBox(width: 10),
                    Text(label, style: const TextStyle(fontWeight: FontWeight.w500)),
                  ],
                ),
              ),
            Padding(
              padding: const EdgeInsets.fromLTRB(20, 20, 20, 6),
              child: Text('Recents', style: TextStyle(fontSize: 12, color: colors.onSurfaceVariant)),
            ),
            Expanded(
              child: ListView(
                padding: const EdgeInsets.only(bottom: 12),
                children: [
                  if (own.isEmpty)
                    Padding(
                      padding: const EdgeInsets.symmetric(horizontal: 20, vertical: 6),
                      child: Text('Chats you start appear here.', style: TextStyle(fontSize: 13, color: colors.onSurfaceVariant)),
                    ),
                  for (final s in own) _session(context, s, colors),
                  if (other.isNotEmpty)
                    Theme(
                      data: Theme.of(context).copyWith(dividerColor: Colors.transparent),
                      child: ExpansionTile(
                        title: Text('Other places', style: TextStyle(fontSize: 12, color: colors.onSurfaceVariant)),
                        tilePadding: const EdgeInsets.symmetric(horizontal: 20),
                        initiallyExpanded: other.any((s) => s.id == model.openId),
                        // A folded chat must not hide a question.
                        subtitle: other.any(_asking) ? Text('Needs you', style: TextStyle(fontSize: 12, color: colors.tertiary)) : null,
                        children: [for (final s in other) _session(context, s, colors)],
                      ),
                    ),
                ],
              ),
            ),
            const Divider(),
            Padding(
              padding: const EdgeInsets.fromLTRB(18, 10, 8, 10),
              child: SizedBox(
                height: 36,
                child: Row(
                  children: [
                    Icon(Icons.circle, size: 8, color: model.error == null ? const Color(0xFF4FA97A) : colors.error),
                    const SizedBox(width: 10),
                    Expanded(
                      child: Text(model.error == null ? 'Connected' : 'Not connected', style: TextStyle(fontSize: 13, color: colors.onSurfaceVariant)),
                    ),
                    if (onUnpair != null)
                      IconButton(tooltip: 'Settings', onPressed: () => showSettings(context, onUnpair!), icon: const Icon(Icons.settings_outlined, size: 18)),
                  ],
                ),
              ),
            ),
          ],
        ),
      ),
    );
  }

  bool _asking(Session s) => model.approvals.any((a) => a.session == s.id);

  Widget _session(BuildContext context, Session s, ColorScheme colors) {
    final asking = _asking(s), selected = s.id == model.openId;
    return _Row(
      selected: selected,
      onTap: () => _open(s.id),
      onLongPress: () => renameChat(context, model, s),
      child: Row(
        children: [
          Expanded(child: Text(titleOf(s), maxLines: 1, overflow: TextOverflow.ellipsis)),
          if (asking)
            Text(
              'Needs you',
              style: TextStyle(fontSize: 12, fontWeight: FontWeight.w500, color: colors.tertiary),
            )
          else if (s.running)
            SizedBox.square(
              dimension: 12,
              child: CircularProgressIndicator(strokeWidth: 2, semanticsLabel: 'Working', color: colors.primary),
            ),
          if (selected)
            IconButton(
              tooltip: 'Rename chat',
              visualDensity: VisualDensity.compact,
              onPressed: () => renameChat(context, model, s),
              icon: const Icon(Icons.edit_outlined, size: 16),
            ),
        ],
      ),
    );
  }
}

class _Row extends StatelessWidget {
  const _Row({required this.selected, required this.onTap, this.onLongPress, required this.child});
  final bool selected;
  final VoidCallback onTap;
  final VoidCallback? onLongPress;
  final Widget child;

  @override
  Widget build(BuildContext context) {
    final touch = Theme.of(context).platform == TargetPlatform.android;
    return Padding(
      padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 1),
      child: Semantics(
        selected: selected,
        child: Material(
          color: selected ? Theme.of(context).colorScheme.surfaceContainerHighest : Colors.transparent,
          borderRadius: BorderRadius.circular(8),
          child: InkWell(
            borderRadius: BorderRadius.circular(8),
            onTap: onTap,
            onLongPress: onLongPress,
            child: Container(
              height: touch ? 48 : 36,
              padding: const EdgeInsets.symmetric(horizontal: 12),
              alignment: Alignment.centerLeft,
              child: DefaultTextStyle.merge(style: const TextStyle(fontSize: 14), child: child),
            ),
          ),
        ),
      ),
    );
  }
}
