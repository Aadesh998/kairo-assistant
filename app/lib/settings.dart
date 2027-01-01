import 'package:material_ui/material_ui.dart';

import 'main.dart';
import 'model.dart';

/// Settings of Kairo, and of this phone when it can be disconnected.
Future<void> showSettings(BuildContext context, Model model, VoidCallback? onUnpair) => showDialog<void>(
  context: context,
  builder: (context) => ListenableBuilder(
    listenable: model,
    builder: (context, _) => AlertDialog(
      title: const Text('Settings'),
      content: SingleChildScrollView(
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            SwitchListTile(
              contentPadding: EdgeInsets.zero,
              title: const Text('Use Telegram too'),
              subtitle: const Text('Also send messages and files to Telegram, and answer there. When off, everything stays in this app.'),
              value: model.telegram,
              onChanged: (on) => attempt(() => model.allowTelegram(on)),
            ),
            const SizedBox(height: 12),
            Text(
              'Files you send or receive are kept on the laptop for 30 days, then deleted. Download the ones you want to keep.'
              '${onUnpair == null ? '' : '\n\nKairo stays connected in the background so that reminders and questions reach you while the app is closed.'}',
              style: TextStyle(fontSize: 13, height: 1.5, color: Theme.of(context).colorScheme.onSurfaceVariant),
            ),
          ],
        ),
      ),
      actions: [
        if (onUnpair != null)
          TextButton(
            onPressed: () {
              Navigator.pop(context);
              onUnpair();
            },
            child: const Text('Disconnect this phone'),
          ),
        FilledButton(onPressed: () => Navigator.pop(context), child: const Text('Done')),
      ],
    ),
  ),
);
