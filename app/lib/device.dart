import 'dart:io';

import 'package:file_selector/file_selector.dart';
import 'package:flutter/services.dart';
import 'package:shared_preferences/shared_preferences.dart';
import 'package:url_launcher/url_launcher.dart';

import 'api.dart';
import 'main.dart';

/// Speech and files on this device: MainActivity.kt on the phone, Kairo itself
/// on the laptop.
const _device = MethodChannel('kairo/device');

/// Turns speech into text; empty when nothing was said.
Future<String> listen(Api api) async {
  if (!Platform.isAndroid) return (await api.call('POST', '/api/listen', null, const Duration(minutes: 5)))['text'];
  try {
    return await _device.invokeMethod<String>('listen') ?? '';
  } on PlatformException {
    throw ApiError(0, 'This phone has no speech recognition. Install the Google app, or use the mic on your keyboard.');
  }
}

/// Reads text out loud, ending what was being read. Empty text only ends it.
Future<void> speak(Api api, String text) async {
  if (Platform.isAndroid) {
    // Markdown signs sound wrong.
    await _device.invokeMethod('speak', text.replaceAll(RegExp(r'[*#`_>|]'), ' '));
  } else {
    await api.call('POST', '/api/speak', {'text': text}, const Duration(minutes: 30));
  }
}

/// Whether files from the laptop come to this app; AlertService.kt reads it too.
const _receive = 'receive_files';

Future<bool> receivesFiles() async => (await SharedPreferences.getInstance()).getBool(_receive) ?? true;

Future<void> setReceivesFiles(bool on) async {
  await (await SharedPreferences.getInstance()).setBool(_receive, on);
  await const MethodChannel('kairo/alerts').invokeMethod('files');
}

/// Any files. The picker plugin would load them into memory on Android.
Future<List<XFile>> pickFiles() async {
  if (!Platform.isAndroid) return openFiles();
  try {
    return [for (final path in await _device.invokeListMethod<String>('pick') ?? []) XFile(path)];
  } on PlatformException {
    throw ApiError(0, 'Could not read that file. The phone may be out of space.');
  }
}

/// Removes the phone's copies of sent files. On the laptop they are the originals.
Future<void> dropCopies(List<XFile> files) async {
  if (!Platform.isAndroid) return;
  for (final f in files) {
    await File(f.path).delete().catchError((_) => File(f.path));
  }
}

Future<void> openFile(Api api, FileInfo f) async {
  if (f.path != null) {
    if (!await launchUrl(Uri.file(f.path!))) say('Could not open the file.');
    return;
  }
  await _device.invokeMethod('download', {'url': '${api.url('/api/files/${f.id}')}', 'token': api.token, 'name': f.name});
  say('Saving to Downloads. Tap the notification to open it.');
}
