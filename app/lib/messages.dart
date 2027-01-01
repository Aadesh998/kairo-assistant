import 'dart:io';

import 'package:flutter/services.dart';
import 'package:flutter_markdown_plus/flutter_markdown_plus.dart';
import 'package:material_ui/material_ui.dart';
import 'package:url_launcher/url_launcher.dart';

import 'api.dart';
import 'device.dart';
import 'main.dart';
import 'model.dart';
import 'theme.dart';

/// Breaks one long block of text into short paragraphs. No word changes.
String readable(String text) {
  if (text.length < 300 || text.contains('\n')) return text;
  final out = StringBuffer();
  var length = 0;
  for (final sentence in text.split(RegExp(r'(?<=[.!?]) (?=[A-Z])'))) {
    if (length > 0) out.write(length > 140 ? '\n\n' : ' ');
    if (length > 140) length = 0;
    out.write(sentence);
    length += sentence.length;
  }
  return out.toString();
}

/// A request. Long ones are folded; [by] names one that Kairo wrote itself.
class UserMessage extends StatefulWidget {
  const UserMessage(this.message, {super.key, required this.api, this.by});
  final Message message;
  final Api api;
  final String? by;
  @override
  State<UserMessage> createState() => _UserMessageState();
}

class _UserMessageState extends State<UserMessage> {
  bool open = false;

  @override
  Widget build(BuildContext context) {
    final colors = Theme.of(context).colorScheme;
    final text = readable(widget.message.text), long = text.length > 420 || '\n'.allMatches(text).length > 9;
    return Align(
      alignment: widget.by == null ? Alignment.centerRight : Alignment.centerLeft,
      child: Container(
        width: widget.by == null ? null : double.infinity,
        margin: EdgeInsets.fromLTRB(widget.by == null ? 56 : 0, 20, 0, 12),
        padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 11),
        decoration: BoxDecoration(
          color: widget.by == null ? colors.surfaceContainerHighest : null,
          border: widget.by == null ? null : Border.all(color: colors.outlineVariant),
          borderRadius: BorderRadius.circular(18),
        ),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            if (widget.by != null)
              Padding(
                padding: const EdgeInsets.only(bottom: 4),
                child: Text(
                  widget.by![0].toUpperCase() + widget.by!.substring(1),
                  style: TextStyle(fontSize: 12.5, fontWeight: FontWeight.w600, color: colors.primary),
                ),
              ),
            if (widget.message.files.isNotEmpty) Files(widget.message.files, api: widget.api),
            if (text.isNotEmpty)
              Text(
                text,
                maxLines: long && !open ? 6 : null,
                overflow: long && !open ? TextOverflow.ellipsis : null,
                style: const TextStyle(fontSize: 15, height: 1.5),
              ),
            if (long)
              TextButton(
                style: TextButton.styleFrom(padding: EdgeInsets.zero, alignment: Alignment.centerLeft),
                onPressed: () => setState(() => open = !open),
                child: Text(open ? 'Show less' : 'Show all'),
              ),
          ],
        ),
      ),
    );
  }
}

/// Markdown in Kairo's reading style.
class Formatted extends StatelessWidget {
  const Formatted(this.text, {super.key, this.small = false});
  final String text;
  final bool small;

  @override
  Widget build(BuildContext context) {
    final colors = Theme.of(context).colorScheme;
    final body = TextStyle(fontFamily: small ? null : serif, fontSize: small ? 15 : 16.5, height: 1.6, color: colors.onSurface);
    final code = TextStyle(fontFamily: 'monospace', fontSize: 13.5, height: 1.5, color: colors.onSurface);
    TextStyle heading(double size) => body.copyWith(fontSize: size, height: 1.35, fontWeight: FontWeight.w600);
    return MarkdownBody(
      data: text,
      softLineBreak: true,
      onTapLink: (_, href, _) => _openLink(href),
      // A remote picture would tell its server what Kairo wrote in the address.
      imageBuilder: (uri, _, alt) => Text('[image: ${alt == null || alt.isEmpty ? uri : alt}]', style: body),
      styleSheet: MarkdownStyleSheet(
        p: body,
        listBullet: body,
        listIndent: 26,
        blockSpacing: 12,
        strong: const TextStyle(fontWeight: FontWeight.w700),
        a: TextStyle(color: colors.primary, decoration: TextDecoration.underline, decorationColor: colors.primary),
        h1: heading(small ? 18 : 24),
        h2: heading(small ? 15.5 : 21),
        h3: heading(18),
        h4: heading(16.5),
        code: code.copyWith(backgroundColor: colors.surfaceContainerHighest),
        codeblockPadding: const EdgeInsets.all(14),
        codeblockDecoration: BoxDecoration(color: colors.surfaceContainerHighest, borderRadius: BorderRadius.circular(10)),
        blockquotePadding: const EdgeInsets.symmetric(horizontal: 14, vertical: 8),
        blockquoteDecoration: BoxDecoration(color: colors.surfaceContainerLow, borderRadius: BorderRadius.circular(10)),
        tableHead: const TextStyle(fontSize: 14, fontWeight: FontWeight.w600),
        tableBody: const TextStyle(fontSize: 14, height: 1.45),
        tableBorder: TableBorder.all(color: colors.outlineVariant),
        tableCellsPadding: const EdgeInsets.symmetric(horizontal: 12, vertical: 8),
        horizontalRuleDecoration: BoxDecoration(
          border: Border(top: BorderSide(color: colors.outlineVariant)),
        ),
      ),
    );
  }

  Future<void> _openLink(String? href) async {
    final uri = Uri.tryParse(href ?? '');
    if (uri == null || !(uri.isScheme('http') || uri.isScheme('https'))) return say('Only web links can be opened.');
    if (!await launchUrl(uri, mode: LaunchMode.externalApplication)) say('Could not open the link.');
  }
}

/// What can be wrong with a reply. The first one also makes Kairo ask next time.
const _wrong = ['You should have asked me first', 'Too long', 'Too short', 'Wrong information', 'Not what I asked for'];

/// Asks what was wrong; null when cancelled.
Future<String?> _askWrong(BuildContext context) {
  final own = TextEditingController();
  final picked = <String>{};
  return showDialog<String>(
    context: context,
    builder: (context) => StatefulBuilder(
      builder: (context, update) {
        final reason = [
          for (final w in _wrong)
            if (picked.contains(w)) w,
          if (own.text.trim().isNotEmpty) own.text.trim(),
        ].join('. ');
        return AlertDialog(
          title: const Text('What should be better?'),
          content: SingleChildScrollView(
            child: Column(
              mainAxisSize: MainAxisSize.min,
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Wrap(
                  spacing: 8,
                  children: [
                    for (final w in _wrong)
                      FilterChip(
                        label: Text(w),
                        selected: picked.contains(w),
                        selectedColor: Theme.of(context).colorScheme.primary.withValues(alpha: .18),
                        checkmarkColor: Theme.of(context).colorScheme.primary,
                        onSelected: (v) => update(() => v ? picked.add(w) : picked.remove(w)),
                      ),
                  ],
                ),
                const SizedBox(height: 12),
                TextField(
                  controller: own,
                  minLines: 1,
                  maxLines: 4,
                  onChanged: (_) => update(() {}),
                  decoration: const InputDecoration(labelText: 'In your own words'),
                ),
              ],
            ),
          ),
          actions: [
            TextButton(onPressed: () => Navigator.pop(context), child: const Text('Cancel')),
            FilledButton(onPressed: reason.isEmpty ? null : () => Navigator.pop(context, reason), child: const Text('Teach')),
          ],
        );
      },
    ),
  );
}

class Reply extends StatefulWidget {
  const Reply(this.message, {super.key, required this.model});
  final Message message;
  final Model model;
  @override
  State<Reply> createState() => _ReplyState();
}

class _ReplyState extends State<Reply> {
  int? rated; // shown at once, while Kairo learns from it
  bool speaking = false;

  Future<void> _rate(int rating) async {
    final m = widget.message;
    var reason = '';
    if (m.rating == rating) {
      rating = 0; // a second tap takes it back
    } else if (rating < 0) {
      final wrong = await _askWrong(context);
      if (wrong == null) return;
      reason = wrong;
    }
    if (!mounted) return;
    setState(() => rated = rating);
    await attempt(() async {
      final learned = await widget.model.rate(m, rating, reason);
      say(
        learned.isNotEmpty
            ? 'Learned: $learned'
            : rating == 0
            ? 'Rating removed'
            : 'Thanks, saved',
      );
    });
    if (mounted) setState(() => rated = null);
  }

  Future<void> _speak() async {
    final start = !speaking;
    setState(() => speaking = start);
    await attempt(() => speak(widget.model.api, start ? widget.message.text : ''));
    if (mounted && start) setState(() => speaking = false);
  }

  @override
  Widget build(BuildContext context) {
    final colors = Theme.of(context).colorScheme, m = widget.message, rating = rated ?? m.rating;
    Widget button(String tip, IconData icon, VoidCallback? onPressed, {bool on = false}) => IconButton(
      tooltip: tip,
      isSelected: on,
      visualDensity: VisualDensity.compact,
      color: on ? colors.primary : colors.onSurfaceVariant,
      onPressed: onPressed,
      icon: Icon(icon, size: 16),
    );
    return Padding(
      padding: const EdgeInsets.only(top: 8, bottom: 4),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Formatted(m.text),
          if (m.files.isNotEmpty) Files(m.files, api: widget.model.api),
          Transform.translate(
            offset: const Offset(-10, 0), // lines the first icon up with the text
            child: Row(
              children: [
                button('Copy reply', Icons.copy_rounded, () {
                  Clipboard.setData(ClipboardData(text: m.text));
                  say('Copied');
                }),
                button('Perfect', rating > 0 ? Icons.thumb_up : Icons.thumb_up_outlined, rated == null ? () => _rate(1) : null, on: rating > 0),
                button('Improve', rating < 0 ? Icons.thumb_down : Icons.thumb_down_outlined, rated == null ? () => _rate(-1) : null, on: rating < 0),
                button(speaking ? 'Stop reading' : 'Read out loud', speaking ? Icons.stop_circle_outlined : Icons.volume_up_outlined, _speak, on: speaking),
              ],
            ),
          ),
        ],
      ),
    );
  }
}

String kindOf(String name) => switch (name.split('.').last.toLowerCase()) {
  'png' || 'jpg' || 'jpeg' || 'webp' || 'gif' || 'bmp' || 'heic' => 'image',
  'pdf' => 'pdf',
  'mp3' || 'm4a' || 'wav' || 'ogg' || 'oga' || 'opus' || 'aac' || 'flac' || 'amr' => 'audio',
  _ => 'file',
};

IconData fileIcon(String kind) => switch (kind) {
  'image' => Icons.image_outlined,
  'pdf' => Icons.picture_as_pdf_outlined,
  'audio' => Icons.graphic_eq,
  _ => Icons.insert_drive_file_outlined,
};

String fileSize(int bytes) => bytes < 1 << 20 ? '${(bytes / 1024).ceil()} KB' : '${(bytes / (1 << 20)).toStringAsFixed(1)} MB';

/// The files on a message: pictures are shown, the rest open on tap.
class Files extends StatelessWidget {
  const Files(this.files, {super.key, required this.api});
  final List<FileInfo> files;
  final Api api;

  @override
  Widget build(BuildContext context) => Padding(
    padding: const EdgeInsets.symmetric(vertical: 6),
    child: Wrap(
      spacing: 8,
      runSpacing: 8,
      children: [
        for (final f in files)
          if (f.kind == 'image' && f.size < 20 << 20 && !f.gone)
            Semantics(
              button: true,
              label: 'Open ${f.name}',
              child: InkWell(
                onTap: () => attempt(() => openFile(api, f)),
                child: ClipRRect(
                  borderRadius: BorderRadius.circular(10),
                  child: _Picture(f, api: api),
                ),
              ),
            )
          else
            ActionChip(
              avatar: Icon(fileIcon(f.kind), size: 16),
              label: Text('${f.name}, ${f.gone ? 'no longer kept' : fileSize(f.size)}', overflow: TextOverflow.ellipsis),
              tooltip: Platform.isAndroid ? 'Download' : 'Open',
              onPressed: f.gone ? null : () => attempt(() => openFile(api, f)),
            ),
      ],
    ),
  );
}

class _Picture extends StatefulWidget {
  const _Picture(this.file, {required this.api});
  final FileInfo file;
  final Api api;
  @override
  State<_Picture> createState() => _PictureState();
}

class _PictureState extends State<_Picture> {
  late final data = widget.api.bytes(widget.file.id);

  @override
  Widget build(BuildContext context) {
    Widget name() => Padding(padding: const EdgeInsets.all(12), child: Text(widget.file.name));
    return FutureBuilder(
      future: data,
      builder: (_, s) => s.hasData
          ? Image.memory(s.data!, height: 180, cacheHeight: 540, fit: BoxFit.contain, errorBuilder: (_, _, _) => name())
          : SizedBox(width: 180, height: 180, child: Center(child: s.hasError ? name() : const CircularProgressIndicator())),
    );
  }
}

/// What Kairo did for one request: a single line that opens to the details.
class Steps extends StatefulWidget {
  const Steps(this.steps, {super.key, required this.working});
  final List<Message> steps;
  final bool working;
  @override
  State<Steps> createState() => _StepsState();
}

class _StepsState extends State<Steps> {
  bool? picked; // open while working, folded when done, until tapped

  @override
  Widget build(BuildContext context) {
    final open = picked ?? widget.working;
    final colors = Theme.of(context).colorScheme;
    final steps = widget.steps, style = TextStyle(fontSize: 14, height: 1.45, color: colors.onSurfaceVariant);
    final label = widget.working ? (steps.isEmpty ? 'Thinking…' : steps.last.text) : (steps.length == 1 ? '1 step' : '${steps.length} steps');
    return Padding(
      padding: const EdgeInsets.symmetric(vertical: 4),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          InkWell(
            borderRadius: BorderRadius.circular(8),
            onTap: steps.isEmpty ? null : () => setState(() => picked = !open),
            child: Padding(
              padding: const EdgeInsets.symmetric(vertical: 8),
              child: Row(
                mainAxisSize: MainAxisSize.min,
                children: [
                  if (widget.working) const Padding(padding: EdgeInsets.only(right: 10), child: WorkingOrb()),
                  Flexible(
                    child: Text(label, maxLines: 1, overflow: TextOverflow.ellipsis, style: style),
                  ),
                  if (steps.isNotEmpty) Icon(open ? Icons.keyboard_arrow_down : Icons.chevron_right, size: 18, color: colors.onSurfaceVariant),
                ],
              ),
            ),
          ),
          if (open)
            Container(
              margin: const EdgeInsets.only(left: 6, top: 2, bottom: 6),
              padding: const EdgeInsets.only(left: 16),
              decoration: BoxDecoration(
                border: Border(left: BorderSide(color: colors.outlineVariant, width: 2)),
              ),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  for (final s in steps)
                    Padding(
                      padding: const EdgeInsets.symmetric(vertical: 4),
                      child: Text(s.text, style: style),
                    ),
                ],
              ),
            ),
        ],
      ),
    );
  }
}

/// The orb, breathing while Kairo works; still when animations are turned off.
class WorkingOrb extends StatefulWidget {
  const WorkingOrb({super.key});
  @override
  State<WorkingOrb> createState() => _WorkingOrbState();
}

class _WorkingOrbState extends State<WorkingOrb> with SingleTickerProviderStateMixin {
  late final breath = AnimationController(vsync: this, duration: const Duration(milliseconds: 900), lowerBound: .72, value: 1);

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    MediaQuery.disableAnimationsOf(context) ? breath.stop() : breath.repeat(reverse: true);
  }

  @override
  void dispose() {
    breath.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => ScaleTransition(
    scale: breath,
    child: Image.asset('assets/orb.png', width: 20, height: 20, semanticLabel: 'Working'),
  );
}
