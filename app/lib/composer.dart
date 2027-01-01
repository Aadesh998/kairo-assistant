import 'package:file_selector/file_selector.dart';
import 'package:flutter/services.dart';
import 'package:material_ui/material_ui.dart';

import 'device.dart';
import 'main.dart';
import 'messages.dart';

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
    required this.onListen,
    this.onStop,
    this.minLines = 1,
    this.suggestion = '',
  });

  final String hint, engine, suggestion;
  final ValueChanged<String> onEngine;
  final Future<bool> Function(String text, List<XFile> files, bool aloud) onSend; // false puts it back
  final Future<String> Function() onListen; // speech to text
  final VoidCallback? onStop; // set while Kairo works
  final int minLines;

  @override
  State<Composer> createState() => _ComposerState();
}

class _ComposerState extends State<Composer> {
  final input = TextEditingController();
  late final focus = FocusNode(onKeyEvent: _key);
  bool sending = false, listening = false, spoke = false, adding = false;
  List<XFile> files = [];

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
    if (e is KeyDownEvent &&
        e.logicalKey == LogicalKeyboardKey.tab &&
        !HardwareKeyboard.instance.isShiftPressed &&
        widget.suggestion.isNotEmpty &&
        input.text.isEmpty) {
      _take();
      return KeyEventResult.handled;
    }
    return KeyEventResult.ignored;
  }

  // Into the box, not sent: the owner may change it first.
  void _take() {
    input.text = widget.suggestion;
    focus.requestFocus();
  }

  Future<void> _send() async {
    final text = input.text.trim();
    if (text.isEmpty && files.isEmpty || sending || adding) return;
    final sent = files, aloud = spoke;
    setState(() {
      sending = true;
      files = [];
      spoke = false;
    });
    input.clear();
    final ok = await widget.onSend(text, sent, aloud);
    if (!mounted) return;
    setState(() {
      sending = false;
      if (!ok) files = [...sent, ...files];
    });
    if (!ok && input.text.isEmpty) input.text = text;
  }

  Future<void> _attach() async {
    setState(() => adding = true);
    await attempt(() async {
      final picked = await pickFiles();
      if (mounted) files = [...files, ...picked];
    });
    if (mounted) setState(() => adding = false);
  }

  // The words land in the box, so a misheard one can be fixed before sending.
  Future<void> _listen() async {
    setState(() => listening = true);
    await attempt(() async {
      final text = await widget.onListen();
      if (!mounted) return;
      if (text.isEmpty) return say('I did not hear anything.');
      input.text = [input.text.trim(), text].where((t) => t.isNotEmpty).join(' ');
      spoke = true;
      focus.requestFocus();
    });
    if (mounted) setState(() => listening = false);
  }

  @override
  Widget build(BuildContext context) {
    final colors = Theme.of(context).colorScheme;
    final box = Container(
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
          if (files.isNotEmpty)
            Padding(
              padding: const EdgeInsets.only(bottom: 10),
              child: Align(
                alignment: Alignment.centerLeft,
                child: Wrap(
                  spacing: 8,
                  runSpacing: 4,
                  children: [
                    for (final f in files)
                      InputChip(
                        avatar: Icon(fileIcon(kindOf(f.name)), size: 16),
                        label: Text(f.name, overflow: TextOverflow.ellipsis),
                        deleteButtonTooltipMessage: 'Remove ${f.name}',
                        onDeleted: () => setState(() => files = [...files]..remove(f)),
                      ),
                  ],
                ),
              ),
            ),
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
              IconButton(tooltip: 'Attach files', onPressed: adding ? null : _attach, icon: const Icon(Icons.add, size: 22)),
              IconButton(
                tooltip: listening ? 'Listening' : 'Speak',
                onPressed: listening ? null : _listen,
                icon: Icon(listening ? Icons.graphic_eq : Icons.mic_none, size: 21, color: listening ? colors.primary : null),
              ),
              if (sending || listening || adding)
                Expanded(
                  child: Text(
                    sending
                        ? 'Sending…'
                        : adding
                        ? 'Adding files…'
                        : 'Listening, stop talking to finish',
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: TextStyle(fontSize: 13, color: colors.onSurfaceVariant),
                  ),
                )
              else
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
                  final empty = value.text.trim().isEmpty && files.isEmpty;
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
    return Column(
      mainAxisSize: MainAxisSize.min,
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        if (widget.suggestion.isNotEmpty)
          ValueListenableBuilder(
            valueListenable: input,
            builder: (_, value, _) => value.text.isNotEmpty
                ? const SizedBox()
                : Padding(
                    padding: const EdgeInsets.only(bottom: 10),
                    child: ActionChip(
                      avatar: Icon(Icons.auto_awesome, size: 15, color: colors.primary),
                      label: Text(widget.suggestion, overflow: TextOverflow.ellipsis),
                      tooltip: 'Use this suggestion',
                      onPressed: _take,
                    ),
                  ),
          ),
        box,
      ],
    );
  }
}
