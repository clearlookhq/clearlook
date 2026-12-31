import 'package:flutter_test/flutter_test.dart';
import 'package:shop/share.dart';

void main() {
  test('a product link is on the app link domain', () async {
    final u = await shareLink('42');
    expect(u.host, isNot(endsWith('.page.link')));
    expect(u.toString(), contains('product%2F42'));
  });
}
