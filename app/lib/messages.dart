import 'package:flutter/services.dart';
import 'package:flutter_markdown_plus/flutter_markdown_plus.dart';
import 'package:material_ui/material_ui.dart';
import 'package:url_launcher/url_launcher.dart';

import 'api.dart';
import 'main.dart';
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
  const UserMessage(this.text, {super.key, this.by});
  final String text;
  final String? by;
  @override
  State<UserMessage> createState() => _UserMessageState();
}

class _UserMessageState extends State<UserMessage> {
  bool open = false;

  @override
  Widget build(BuildContext context) {
    final colors = Theme.of(context).colorScheme;
    final text = readable(widget.text), long = text.length > 420 || '\n'.allMatches(text).length > 9;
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
                  widget.by!,
                  style: TextStyle(fontSize: 12.5, fontWeight: FontWeight.w600, color: colors.primary),
                ),
              ),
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

class Reply extends StatelessWidget {
  const Reply(this.text, {super.key});
  final String text;

  @override
  Widget build(BuildContext context) => Padding(
    padding: const EdgeInsets.only(top: 8, bottom: 4),
    child: Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Formatted(text),
        IconButton(
          tooltip: 'Copy reply',
          color: Theme.of(context).colorScheme.onSurfaceVariant,
          alignment: Alignment.centerLeft,
          padding: EdgeInsets.zero,
          onPressed: () {
            Clipboard.setData(ClipboardData(text: text));
            say('Copied');
          },
          icon: const Icon(Icons.copy_rounded, size: 16),
        ),
      ],
    ),
  );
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
  bool open = false;

  @override
  Widget build(BuildContext context) {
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
            onTap: steps.isEmpty ? null : () => setState(() => open = !open),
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
