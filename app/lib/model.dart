import 'dart:async';

import 'package:flutter/foundation.dart';

import 'api.dart';

/// Everything on screen. Kairo owns the data; this mirrors it live.
class Model extends ChangeNotifier {
  Model(this.api, {this.onNotice, this.onUnpaired, this.onSpeak}) {
    _watch();
  }

  final Api api;
  final void Function(String text)? onNotice;
  final void Function()? onUnpaired;
  final void Function(String reply)? onSpeak;

  String name = 'Kairo', owner = '';
  List<Session> sessions = [];
  List<Approval> approvals = [];
  DateTime? claudeLimitedUntil;
  String? error = 'Connecting…';

  String? page; // today, activity, commands or learned; null for the chats
  bool get today => page == 'today';
  Map<String, dynamic>? activity;
  Map<String, dynamic>? commands;
  List<dynamic>? learned;
  bool telegram = false; // also sends to Telegram
  String? _aloud; // the chat whose next reply is read out, as it was asked by voice
  Map<String, dynamic>? day;

  FileInfo? preview; // the file shown next to the chat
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
              await loadPage();
            case 'status' || 'approvals':
              await refresh();
              if (today || page == 'activity') await loadPage(); // Kairo may have added a task or job
            case 'today':
              if (today) await loadDay();
            case 'activity':
              if (page == 'activity') await loadPage();
            case 'learned':
              await reload(); // a rating may have changed on another device
              if (page == 'learned') await loadPage();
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
    telegram = j['telegram'] ?? false;
    sessions = [for (final s in j['sessions']) Session(s)];
    approvals = [for (final a in j['approvals']) Approval(a)];
    final until = j['claude_limited_until'];
    claudeLimitedUntil = until == null ? null : DateTime.parse(until).toLocal();
    error = null;
    notifyListeners();
  }

  Future<void> showPage(String name) {
    openId = null;
    preview = null;
    messages = [];
    page = name;
    notifyListeners();
    return loadPage();
  }

  Future<void> loadPage() async {
    switch (page) {
      case 'today':
        return loadDay();
      case 'activity':
        activity = await api.call('GET', '/api/activity');
      case 'commands':
        commands = await api.call('GET', '/api/commands');
      case 'learned':
        learned = await api.call('GET', '/api/memories');
    }
    notifyListeners();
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

  void look(FileInfo? file) {
    preview = file;
    notifyListeners();
  }

  Future<void> show(String? id) {
    if (id != openId) preview = null;
    openId = id;
    page = null;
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
    final fresh = [for (final m in list) Message(m)];
    messages = [...messages, ...fresh];
    notifyListeners();
    final reply = fresh.where((m) => m.role == 'assistant').lastOrNull;
    if (reply != null && _aloud == id) {
      _aloud = null;
      onSpeak?.call(reply.text);
    }
  });

  /// Loads the open chat again, for changes to messages it already has.
  Future<void> reload() => _loading = _loading.catchError((_) {}).then((_) async {
    final id = openId;
    if (id == null) return;
    final list = await api.call('GET', '/api/sessions/$id/messages?after=0');
    if (id != openId) return;
    messages = [for (final m in list) Message(m)];
    notifyListeners();
  });

  /// Rates a reply (1, -1, or 0 to take it back); returns what Kairo learned.
  Future<String> rate(Message m, int rating, [String reason = '']) async {
    final out = await api.call('POST', '/api/messages/${m.id}/feedback', {'rating': rating, 'reason': reason}, const Duration(minutes: 2));
    await reload();
    return out['learned'];
  }

  /// Starts a new chat with its first message.
  Future<void> start(String text, String engine, {List<int> files = const [], bool aloud = false}) async {
    final id = (await api.call('POST', '/api/sessions'))['id'];
    if (engine != 'auto') await api.call('PATCH', '/api/sessions/$id', {'engine': engine});
    if (aloud) _aloud = id;
    await api.call('POST', '/api/sessions/$id/messages', {'text': text, 'files': files});
    await refresh();
    await show(id);
  }

  Future<void> send(String text, {List<int> files = const [], bool aloud = false}) {
    if (aloud) _aloud = openId;
    return api.call('POST', '/api/sessions/$openId/messages', {'text': text, 'files': files});
  }

  Future<void> allowTelegram(bool on) async {
    await api.call('POST', '/api/telegram', {'on': on});
    await refresh();
  }

  Future<void> stop() => api.call('POST', '/api/sessions/$openId/stop');

  Future<void> change(String id, {String? title, String? engine, bool? pinned}) async {
    await api.call('PATCH', '/api/sessions/$id', {'title': ?title, 'engine': ?engine, 'pinned': ?pinned});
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
