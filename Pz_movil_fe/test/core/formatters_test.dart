import 'package:flutter_test/flutter_test.dart';
import 'package:intl/date_symbol_data_local.dart';

import 'package:pujaz_mobile/core/formatters/formatters.dart';

void main() {
  setUpAll(() => initializeDateFormatting('es_CO'));

  test('formats Colombian pesos without decimal places', () {
    expect(formatCop(125000), contains('125.000'));
  });

  test('puts the peso sign first, like the web', () {
    expect(formatCop(150000), r'$ 150.000');
  });

  test('formats US dollars with cents and Colombian punctuation', () {
    expect(formatUsd(34.2), r'US$ 34,20');
    expect(formatUsd(1234.5), r'US$ 1.234,50');
  });

  test('approxUsd shows the dollar price only when the gateway sends one', () {
    expect(approxUsd(34.2), r'≈ US$ 34,20');
    expect(approxUsd(30), r'≈ US$ 30,00');
    expect(approxUsd(null), isNull);
    expect(approxUsd('34.2'), isNull);
  });

  test('formats ISO dates using the local date format', () {
    expect(formatDate('2026-10-31T12:30:00Z'), contains('2026'));
  });
}
