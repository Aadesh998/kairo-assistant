import 'dart:io';

import 'package:material_ui/material_ui.dart';

import 'api.dart';
import 'main.dart';
import 'theme.dart';

class PairScreen extends StatefulWidget {
  const PairScreen({super.key, required this.onPaired});
  final Future<void> Function(String address, String token) onPaired;
  @override
  State<PairScreen> createState() => _PairScreenState();
}

class _PairScreenState extends State<PairScreen> {
  final address = TextEditingController(), code = TextEditingController();
  bool busy = false;

  @override
  void dispose() {
    address.dispose();
    code.dispose();
    super.dispose();
  }

  Future<void> _pair() async {
    setState(() => busy = true);
    await attempt(() async {
      final to = address.text.trim();
      final token = await Api.pair(to, code.text.trim(), Platform.localHostname);
      await widget.onPaired(to, token);
    });
    if (mounted) setState(() => busy = false);
  }

  @override
  Widget build(BuildContext context) => Scaffold(
    body: SafeArea(
      child: ListView(
        padding: const EdgeInsets.all(24),
        children: [
          const SizedBox(height: 48),
          Image.asset('assets/orb.png', width: 56, height: 56, alignment: Alignment.centerLeft, excludeFromSemantics: true),
          const SizedBox(height: 20),
          const Text('Connect to your computer', style: TextStyle(fontFamily: serif, fontSize: 30, height: 1.2)),
          const SizedBox(height: 12),
          Text(
            'Turn on Tailscale on this phone, then run "kairo pair" on your computer and enter what it shows.',
            style: TextStyle(color: Theme.of(context).colorScheme.onSurfaceVariant, height: 1.5),
          ),
          const SizedBox(height: 32),
          TextField(
            controller: address,
            keyboardType: TextInputType.url,
            autocorrect: false,
            decoration: const InputDecoration(labelText: 'Address', hintText: '100.64.0.1:8767', border: OutlineInputBorder()),
          ),
          const SizedBox(height: 16),
          TextField(
            controller: code,
            autocorrect: false,
            textCapitalization: TextCapitalization.characters,
            decoration: const InputDecoration(labelText: 'Code', hintText: 'ABCD-EFGH', border: OutlineInputBorder()),
            onSubmitted: (_) => _pair(),
          ),
          const SizedBox(height: 24),
          FilledButton(onPressed: busy ? null : _pair, child: Text(busy ? 'Connecting…' : 'Connect')),
        ],
      ),
    ),
  );
}
