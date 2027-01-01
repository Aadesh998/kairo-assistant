import 'dart:io';

import 'package:flutter/services.dart';
import 'package:material_ui/material_ui.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'api.dart';
import 'device.dart';
import 'home.dart';
import 'model.dart';
import 'pair.dart';
import 'theme.dart';

final messenger = GlobalKey<ScaffoldMessengerState>();

/// A short message at the top, where it never covers Send, Stop or Allow.
void say(Object text) {
  final at = messenger.currentState;
  if (at == null) return;
  final screen = MediaQuery.of(at.context);
  final side = screen.size.width > 560 ? (screen.size.width - 520) / 2 : 16.0;
  final below = screen.size.height - screen.viewInsets.bottom - screen.padding.vertical - 180;
  at.showSnackBar(SnackBar(content: Text('$text'), behavior: SnackBarBehavior.floating, margin: EdgeInsets.fromLTRB(side, 0, side, below < 0 ? 0 : below)));
}

/// Runs an action and shows why it failed, if it does.
Future<bool> attempt(Future<void> Function() action) async {
  try {
    await action();
    return true;
  } catch (e) {
    say(e is ApiError ? e.message : 'Can\'t reach Kairo. Please try again.');
    return false;
  }
}

/// Notifications while the app is closed: AlertService.kt.
const _alerts = MethodChannel('kairo/alerts');

void main() => runApp(const KairoApp());

class KairoApp extends StatefulWidget {
  const KairoApp({super.key});
  @override
  State<KairoApp> createState() => _KairoAppState();
}

class _KairoAppState extends State<KairoApp> {
  Model? model;
  bool ready = false;

  @override
  void initState() {
    super.initState();
    _start();
  }

  Future<void> _start() async {
    if (Platform.isLinux) {
      final env = Platform.environment;
      final home = env['KAIRO_HOME'] ?? '${env['HOME']}/.kairo';
      _connect(Api.local('$home/kairo.sock'));
      return;
    }
    final prefs = await SharedPreferences.getInstance();
    final address = prefs.getString('address'), token = prefs.getString('token');
    if (address != null && token != null) {
      _connect(Api.remote(address, token));
    } else {
      setState(() => ready = true);
    }
  }

  void _connect(Api api) {
    setState(() {
      ready = true;
      model = Model(api, onNotice: say, onUnpaired: _forget, onSpeak: (text) => attempt(() => speak(api, text)));
    });
    if (Platform.isAndroid) _startAlerts();
  }

  Future<void> _startAlerts() async {
    _alerts.setMethodCallHandler((call) async => _openChat(call.arguments));
    _openChat(await _alerts.invokeMethod<String>('start'));
  }

  // The id comes from outside the app and ends up in a URL.
  void _openChat(String? id) {
    if (id == 'today' || id == 'activity') {
      attempt(() async => model?.showPage(id!));
      return;
    }
    if (id != null && RegExp(r'^[\w-]+$').hasMatch(id)) attempt(() async => model?.show(id));
  }

  Future<void> _paired(String address, String token) async {
    final prefs = await SharedPreferences.getInstance();
    await prefs.setString('address', address);
    await prefs.setString('token', token);
    _connect(Api.remote(address, token));
  }

  Future<void> _forget() async {
    final prefs = await SharedPreferences.getInstance();
    await prefs.remove('token');
    if (Platform.isAndroid) await _alerts.invokeMethod('stop');
    final old = model;
    setState(() => model = null);
    old?.dispose();
    say('This device is no longer paired.');
  }

  @override
  Widget build(BuildContext context) => MaterialApp(
    title: 'Kairo',
    theme: kairoTheme(Brightness.light),
    darkTheme: kairoTheme(Brightness.dark),
    scaffoldMessengerKey: messenger,
    debugShowCheckedModeBanner: false,
    home: !ready
        ? const Scaffold()
        : model == null
        ? PairScreen(onPaired: _paired)
        : Home(model: model!, onUnpair: Platform.isLinux ? null : _forget),
  );
}
