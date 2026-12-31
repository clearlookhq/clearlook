/// Turns a Dart stack trace into the crash report's frames, innermost first.
///
///   #0      Checkout.pay (package:shop/checkout.dart:42:7)
///   #1      _rootRun (dart:async/zone.dart:1399:13)
List<Map<String, Object?>> parseStack(StackTrace? stack, {String? appPackage}) {
  if (stack == null) return const [];
  final text = stack.toString();
  if (text.contains("build_id: '")) return parseOffsetStack(text);
  final out = <Map<String, Object?>>[];
  final re = RegExp(r'^#\d+\s+(.+?) \((.+?)(?::(\d+))?(?::(\d+))?\)$');
  for (final raw in text.split('\n')) {
    final line = raw.trim();
    if (line.isEmpty) continue;
    final m = re.firstMatch(line);
    if (m == null) continue;
    final fn = m.group(1)!;
    final file = m.group(2)!;
    var module = '';
    var function = fn;
    final dot = fn.lastIndexOf('.');
    if (dot > 0 && !fn.startsWith('<')) {
      module = fn.substring(0, dot);
      function = fn.substring(dot + 1);
    }
    final inApp = file.startsWith('package:')
        ? (appPackage == null
            ? !_notApp.any((p) => file.startsWith('package:$p/'))
            : file.startsWith('package:$appPackage/'))
        : false;
    out.add({
      'module': module,
      'function': function,
      'file': file,
      'line': int.tryParse(m.group(3) ?? '') ?? 0,
      'in_app': inApp,
    });
    if (out.length >= 200) break;
  }
  return out;
}

const _notApp = ['flutter', 'clearlook', 'go_router', 'provider', 'riverpod', 'bloc', 'flutter_bloc', 'dio', 'http'];

/// A release build made with --split-debug-info (or --obfuscate) prints offsets, not names:
///
///   build_id: '6a82acfb4d4b4b6c6fc1a4d9a3ac1d7e'
///   isolate_dso_base: 7b2b3d5000, vm_dso_base: 7b2b3d5000
///       #00 abs 0000007b2b6c8e9b virt 00000000002f3e9b _kDartIsolateSnapshotInstructions+0x2a0e9b
///
/// Each frame keeps the build ID and its offset in the app's code (virt), so the server can name it
/// with the build's symbol file (clearlook symbols upload --kind flutter).
List<Map<String, Object?>> parseOffsetStack(String text) {
  final id = RegExp(r"build_id: '([0-9a-fA-F]+)'").firstMatch(text)?.group(1) ?? '';
  final base = int.tryParse(RegExp(r'isolate_dso_base: ([0-9a-fA-F]+)').firstMatch(text)?.group(1) ?? '', radix: 16);
  // the first 16 bytes of the build ID, as a UUID: the server reads uploaded files the same way
  final uuid = id.length >= 32
      ? '${id.substring(0, 8)}-${id.substring(8, 12)}-${id.substring(12, 16)}-${id.substring(16, 20)}-${id.substring(20, 32)}'
      : '';
  final frame = RegExp(r'^\s*#\d+\s+abs\s+([0-9a-fA-F]+)(?:\s+virt\s+([0-9a-fA-F]+))?');
  final out = <Map<String, Object?>>[];
  for (final line in text.split('\n')) {
    final m = frame.firstMatch(line);
    if (m == null) continue;
    var virt = int.tryParse(m.group(2) ?? '', radix: 16);
    final abs = int.tryParse(m.group(1)!, radix: 16);
    if (virt == null && abs != null && base != null && abs >= base) virt = abs - base;
    if (virt == null) continue;
    final hex = '0x${virt.toRadixString(16)}';
    out.add({
      'module': 'libapp.so',
      'function': hex,
      'file': '',
      'line': 0,
      'in_app': true,
      'address': hex,
      if (uuid.isNotEmpty) 'image_uuid': uuid,
      if (uuid.isNotEmpty) 'image_addr': '0x0',
    });
    if (out.length >= 200) break;
  }
  return out;
}
