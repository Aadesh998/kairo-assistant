import 'package:material_ui/material_ui.dart';

import 'api.dart';
import 'model.dart';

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
                  Text(model.name, style: const TextStyle(fontFamily: 'SourceSerif4', fontSize: 20, fontWeight: FontWeight.w600)),
                ],
              ),
            ),
            _Row(
              selected: model.openId == null,
              onTap: () => _open(null),
              child: Row(
                children: [
                  Icon(Icons.add, size: 18, color: colors.primary),
                  const SizedBox(width: 10),
                  const Text('New chat', style: TextStyle(fontWeight: FontWeight.w500)),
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
                children: [for (final s in model.sessions) _session(s, colors)],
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
                    if (onUnpair != null) IconButton(tooltip: 'Disconnect this phone', onPressed: onUnpair, icon: const Icon(Icons.logout, size: 18)),
                  ],
                ),
              ),
            ),
          ],
        ),
      ),
    );
  }

  Widget _session(Session s, ColorScheme colors) {
    final asking = model.approvals.any((a) => a.session == s.id);
    return _Row(
      selected: s.id == model.openId,
      onTap: () => _open(s.id),
      child: Row(
        children: [
          Expanded(child: Text(s.title, maxLines: 1, overflow: TextOverflow.ellipsis)),
          if (asking)
            Text('Needs you', style: TextStyle(fontSize: 12, fontWeight: FontWeight.w500, color: colors.tertiary))
          else if (s.running)
            SizedBox.square(dimension: 12, child: CircularProgressIndicator(strokeWidth: 2, semanticsLabel: 'Working', color: colors.primary)),
        ],
      ),
    );
  }
}

class _Row extends StatelessWidget {
  const _Row({required this.selected, required this.onTap, required this.child});
  final bool selected;
  final VoidCallback onTap;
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
