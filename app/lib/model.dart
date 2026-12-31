import 'dart:async';

import 'package:flutter/foundation.dart';

import 'api.dart';

/// Everything on screen. Kairo owns the data; this mirrors it live.
class Model extends ChangeNotifier {
  Model(this.api, {this.onNotice, this.onUnpaired}) {
    _watch();
  }

  final Api api;
  final void Function(String text)? onNotice;
  final void Function()? onUnpaired;

  String name = 'Kairo', owner = '';
  List<Session> sessions = [];
  List<Approval> approvals = [];
  DateTime? claudeLimitedUntil;
  String? error = 'Connecting…';

  bool today = false; // the Today page is open
  Map<String, dynamic>? day;

  String? openId;
  List<Message> messages = [];
  bool _closed = false;
  Future<void> _loading = Future.value();

  Session? get open => sessions.where((s) => s.id == openId).firstOrNull;

  Future<void> _watch() async {
    while (!_closed) {
      try {
        await for (final e in api.events()) {
          switch (e['kind']) {
            case 'hello':
              await refresh();
              await _loadNew();
              if (today) await loadDay();
            case 'status' || 'approvals':
              await refresh();
              if (today) await loadDay(); // Kairo may have added a task
            case 'today':
              if (today) await loadDay();
            case 'message':
              if (e['session'] == openId) await _loadNew();
              await refresh();
            case 'notice':
              onNotice?.call(e['text'] ?? '');
          }
        }
        _fail('Kairo went offline. Reconnecting…');
      } on ApiError catch (e) {
        if (e.status == 401) {
          _closed = true;
          onUnpaired?.call();
          return;
        }
        _fail(e.message);
      } catch (_) {
        _fail('Can\'t reach Kairo. Retrying…');
      }
      await Future.delayed(const Duration(seconds: 2));
    }
  }

  void _fail(String text) {
    error = text;
    notifyListeners();
  }

  Future<void> refresh() async {
    final j = await api.call('GET', '/api/state');
    name = j['name'];
    owner = j['owner'];
    sessions = [for (final s in j['sessions']) Session(s)];
    approvals = [for (final a in j['approvals']) Approval(a)];
    final until = j['claude_limited_until'];
    claudeLimitedUntil = until == null ? null : DateTime.parse(until).toLocal();
    error = null;
    notifyListeners();
  }

  Future<void> showToday() {
    openId = null;
    messages = [];
    today = true;
    notifyListeners();
    return loadDay();
  }

  Future<void> loadDay() async {
    day = await api.call('GET', '/api/today');
    notifyListeners();
  }

  /// Changes something on the Today page and shows the result.
  Future<void> edit(String method, String path, [Object? body]) async {
    await api.call(method, path, body);
    await loadDay();
  }

  Future<void> show(String? id) {
    openId = id;
    today = false;
    messages = [];
    notifyListeners();
    return _loadNew();
  }

  // One load at a time, so no message is added twice.
  Future<void> _loadNew() => _loading = _loading.catchError((_) {}).then((_) async {
    final id = openId;
    if (id == null) return;
    final after = messages.lastOrNull?.id ?? 0;
    final list = await api.call('GET', '/api/sessions/$id/messages?after=$after');
    if (id != openId) return;
    messages = [...messages, for (final m in list) Message(m)];
    notifyListeners();
  });

  /// Starts a new chat with its first message.
  Future<void> start(String text, String engine) async {
    final id = (await api.call('POST', '/api/sessions'))['id'];
    if (engine != 'auto') await api.call('PATCH', '/api/sessions/$id', {'engine': engine});
    await api.call('POST', '/api/sessions/$id/messages', {'text': text});
    await refresh();
    await show(id);
  }

  Future<void> send(String text) => api.call('POST', '/api/sessions/$openId/messages', {'text': text});

  Future<void> stop() => api.call('POST', '/api/sessions/$openId/stop');

  Future<void> change(String id, {String? title, String? engine}) async {
    await api.call('PATCH', '/api/sessions/$id', {'title': ?title, 'engine': ?engine});
    await refresh();
  }

  Future<void> answer(Approval a, String answer) async {
    try {
      await api.call('POST', '/api/approvals/${a.id}', {'answer': answer});
    } on ApiError catch (e) {
      if (e.status != 410) rethrow; // answered elsewhere already
    }
    await refresh();
  }

  @override
  void notifyListeners() {
    if (!_closed) super.notifyListeners();
  }

  @override
  void dispose() {
    _closed = true;
    api.close();
    super.dispose();
  }
}
