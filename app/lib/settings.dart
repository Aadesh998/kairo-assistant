import 'package:material_ui/material_ui.dart';

import 'device.dart';
import 'main.dart';

/// Settings of this phone.
Future<void> showSettings(BuildContext context, VoidCallback onUnpair) async {
  var receive = await receivesFiles();
  if (!context.mounted) return;
  await showDialog<void>(
    context: context,
    builder: (context) => StatefulBuilder(
      builder: (context, update) => AlertDialog(
        title: const Text('Settings'),
        content: SingleChildScrollView(
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              SwitchListTile(
                contentPadding: EdgeInsets.zero,
                title: const Text('Receive files here'),
                subtitle: const Text('Files Kairo sends, such as APKs, are saved to Downloads. When off, they go to Telegram.'),
                value: receive,
                onChanged: (on) {
                  update(() => receive = on);
                  attempt(() => setReceivesFiles(on));
                },
              ),
              const SizedBox(height: 12),
              Text(
                'Kairo stays connected in the background so that files, reminders and questions reach you while the app is closed.',
                style: TextStyle(fontSize: 13, height: 1.5, color: Theme.of(context).colorScheme.onSurfaceVariant),
              ),
            ],
          ),
        ),
        actions: [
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
}
