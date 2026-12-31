import 'package:flutter/services.dart';
import 'package:material_ui/material_ui.dart';

const engines = {'auto': 'Auto', 'claude': 'Claude', 'codex': 'Codex'};
const _about = {'auto': 'Claude, then Codex at its limit', 'claude': 'Always Claude', 'codex': 'Always Codex'};

/// The message box. Enter sends; Shift+Enter starts a new line.
class Composer extends StatefulWidget {
  const Composer({
    super.key,
    required this.hint,
    required this.engine,
    required this.onEngine,
    required this.onSend,
    this.onStop,
    this.minLines = 1,
  });

  final String hint, engine;
  final ValueChanged<String> onEngine;
  final Future<bool> Function(String text) onSend; // false puts the text back
  final VoidCallback? onStop; // set while Kairo works
  final int minLines;

  @override
  State<Composer> createState() => _ComposerState();
}

class _ComposerState extends State<Composer> {
  final input = TextEditingController();
  late final focus = FocusNode(onKeyEvent: _key);
  bool sending = false;

  @override
  void dispose() {
    input.dispose();
    focus.dispose();
    super.dispose();
  }

  KeyEventResult _key(FocusNode _, KeyEvent e) {
    if (e is KeyDownEvent && e.logicalKey == LogicalKeyboardKey.enter && !HardwareKeyboard.instance.isShiftPressed && !input.value.isComposingRangeValid) {
      _send();
      return KeyEventResult.handled;
    }
    return KeyEventResult.ignored;
  }

  Future<void> _send() async {
    final text = input.text.trim();
    if (text.isEmpty || sending) return;
    sending = true;
    input.clear();
    final ok = await widget.onSend(text);
    sending = false;
    if (!ok && mounted && input.text.isEmpty) input.text = text;
  }

  @override
  Widget build(BuildContext context) {
    final colors = Theme.of(context).colorScheme;
    return Container(
      decoration: BoxDecoration(
        color: colors.surfaceContainerHigh,
        borderRadius: BorderRadius.circular(20),
        border: Border.all(color: colors.outlineVariant),
        boxShadow: const [BoxShadow(color: Color(0x14000000), blurRadius: 16, offset: Offset(0, 4))],
      ),
      padding: const EdgeInsets.fromLTRB(18, 14, 10, 10),
      child: Column(
        mainAxisSize: MainAxisSize.min,
        children: [
          TextField(
            controller: input,
            focusNode: focus,
            autofocus: Theme.of(context).platform == TargetPlatform.linux,
            minLines: widget.minLines,
            maxLines: 10,
            style: const TextStyle(fontSize: 16, height: 1.5),
            decoration: InputDecoration.collapsed(
              hintText: widget.hint,
              hintStyle: TextStyle(color: colors.onSurfaceVariant),
            ),
          ),
          const SizedBox(height: 8),
          Row(
            children: [
              const Spacer(),
              PopupMenuButton<String>(
                tooltip: 'Choose who answers',
                initialValue: widget.engine,
                onSelected: widget.onEngine,
                itemBuilder: (_) => [
                  for (final e in engines.entries)
                    PopupMenuItem(
                      value: e.key,
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        mainAxisSize: MainAxisSize.min,
                        children: [
                          Text(e.value),
                          Text(_about[e.key]!, style: TextStyle(fontSize: 12, color: colors.onSurfaceVariant)),
                        ],
                      ),
                    ),
                ],
                child: Padding(
                  padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 10),
                  child: Row(
                    children: [
                      Text(engines[widget.engine] ?? widget.engine, style: TextStyle(fontSize: 13, color: colors.onSurfaceVariant)),
                      Icon(Icons.keyboard_arrow_down, size: 18, color: colors.onSurfaceVariant),
                    ],
                  ),
                ),
              ),
              const SizedBox(width: 4),
              ValueListenableBuilder(
                valueListenable: input,
                builder: (context, value, _) {
                  final empty = value.text.trim().isEmpty;
                  final stop = empty && widget.onStop != null;
                  return IconButton.filled(
                    tooltip: stop ? 'Stop' : 'Send',
                    onPressed: stop
                        ? widget.onStop
                        : empty
                        ? null
                        : _send,
                    style: IconButton.styleFrom(shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(12))),
                    icon: Icon(stop ? Icons.stop_rounded : Icons.arrow_upward_rounded, size: 20),
                  );
                },
              ),
            ],
          ),
        ],
      ),
    );
  }
}
