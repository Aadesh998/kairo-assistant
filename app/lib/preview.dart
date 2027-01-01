import 'dart:io';
import 'dart:typed_data';

import 'package:material_ui/material_ui.dart';

import 'api.dart';
import 'device.dart';
import 'main.dart';
import 'messages.dart';
import 'model.dart';
import 'theme.dart';

/// A file of a chat, shown next to it, or over it where there is no room.
class Preview extends StatefulWidget {
  const Preview(this.file, {super.key, required this.model});
  final FileInfo file;
  final Model model;
  @override
  State<Preview> createState() => _PreviewState();
}

class _PreviewState extends State<Preview> {
  FileInfo get file => widget.file;
  Api get api => widget.model.api;
  bool get picture => file.kind == 'image' && file.size < 20 << 20;
  late final Future<dynamic> data = picture
      ? api.bytes(file.id)
      : api.call('GET', '/api/files/${file.id}/preview', null, const Duration(seconds: 60)); // Office files take a moment

  Widget _body(BuildContext context, Object data) {
    if (data is Uint8List) {
      return InteractiveViewer(
        maxScale: 8,
        child: Center(
          child: Image.memory(data, semanticLabel: file.name, errorBuilder: (_, _, _) => _message('This picture cannot be shown here.')),
        ),
      );
    }
    final info = data as Map<String, dynamic>;
    final int pages = info['pages'] ?? 0;
    if (pages > 0) {
      return ListView.builder(
        padding: const EdgeInsets.all(12),
        itemCount: pages,
        itemBuilder: (_, i) => _Page(file, i + 1, pages, api: api),
      );
    }
    final String? text = info['text'];
    if (text == null) return _message('There is no preview for this kind of file.');
    return SingleChildScrollView(
      padding: const EdgeInsets.all(18),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          const SizedBox(width: double.infinity), // keeps short texts on the left
          if (RegExp(r'\.(md|markdown)$', caseSensitive: false).hasMatch(file.name))
            SelectionArea(child: Formatted(text, small: true))
          else
            SelectableText(text, style: mono),
          if (info['cut'] == true) const Padding(padding: EdgeInsets.only(top: 16), child: Text('This is only the beginning. Open the file to see all of it.')),
        ],
      ),
    );
  }

  Widget _message(String text) => Center(
    child: Padding(
      padding: const EdgeInsets.all(24),
      child: Column(
        mainAxisSize: MainAxisSize.min,
        children: [
          Icon(fileIcon(file.kind), size: 40, color: Theme.of(context).colorScheme.onSurfaceVariant),
          const SizedBox(height: 14),
          Text(text, textAlign: TextAlign.center),
        ],
      ),
    ),
  );

  @override
  Widget build(BuildContext context) {
    final colors = Theme.of(context).colorScheme;
    return Material(
      color: colors.surfaceContainerLow,
      child: SafeArea(
        child: Column(
          children: [
            SizedBox(
              height: 56,
              child: Row(
                children: [
                  const SizedBox(width: 18),
                  Icon(fileIcon(file.kind), size: 18, color: colors.onSurfaceVariant),
                  const SizedBox(width: 10),
                  Expanded(
                    child: Text(
                      file.name,
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: const TextStyle(fontWeight: FontWeight.w600),
                    ),
                  ),
                  Text(fileSize(file.size), style: TextStyle(fontSize: 13, color: colors.onSurfaceVariant)),
                  IconButton(
                    tooltip: Platform.isAndroid ? 'Download file' : 'Open in its app',
                    onPressed: () => attempt(() => openFile(api, file)),
                    icon: Icon(Platform.isAndroid ? Icons.download_outlined : Icons.open_in_new, size: 18),
                  ),
                  IconButton(tooltip: 'Close preview', onPressed: () => widget.model.look(null), icon: const Icon(Icons.close, size: 18)),
                  const SizedBox(width: 6),
                ],
              ),
            ),
            const Divider(),
            Expanded(
              child: FutureBuilder(
                future: data,
                builder: (context, s) => s.hasError
                    ? _message(s.error is ApiError ? (s.error as ApiError).message : 'Could not load this file.')
                    : s.hasData
                    ? _body(context, s.data as Object)
                    : const Center(child: CircularProgressIndicator()),
              ),
            ),
          ],
        ),
      ),
    );
  }
}

/// One page of a PDF, drawn on the laptop when it is scrolled to.
class _Page extends StatefulWidget {
  const _Page(this.file, this.number, this.count, {required this.api});
  final FileInfo file;
  final int number, count;
  final Api api;
  @override
  State<_Page> createState() => _PageState();
}

class _PageState extends State<_Page> with AutomaticKeepAliveClientMixin {
  late final data = widget.api.bytes(widget.file.id, '/preview?page=${widget.number}');

  @override
  bool get wantKeepAlive => widget.count <= 30; // longer ones are drawn again, to save memory

  @override
  Widget build(BuildContext context) {
    super.build(context);
    return Padding(
      padding: const EdgeInsets.only(bottom: 12),
      child: FutureBuilder(
        future: data,
        builder: (_, s) => s.hasData
            ? Tooltip(
                message: 'Click to zoom',
                child: InkWell(
                  onTap: () => showDialog<void>(
                    context: context,
                    builder: (_) => Dialog.fullscreen(
                      child: Stack(
                        children: [
                          Positioned.fill(
                            child: InteractiveViewer(maxScale: 8, child: Center(child: Image.memory(s.data!))),
                          ),
                          const Positioned(top: 12, right: 12, child: CloseButton()),
                        ],
                      ),
                    ),
                  ),
                  child: Image.memory(s.data!, width: double.infinity, fit: BoxFit.fitWidth, semanticLabel: 'Page ${widget.number} of ${widget.count}'),
                ),
              )
            : AspectRatio(
                aspectRatio: 1 / 1.414, // A4, so the list does not jump
                child: Center(child: s.hasError ? Text('Page ${widget.number} could not be shown.') : const CircularProgressIndicator()),
              ),
      ),
    );
  }
}
