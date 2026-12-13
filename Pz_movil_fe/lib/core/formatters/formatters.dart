import 'package:intl/intl.dart';

// Igual que en la web: «$ 150.000». El formato de moneda de es_CO pone el símbolo al final,
// así que se usa el formato de número (puntos de miles) y el símbolo va adelante.
final _number = NumberFormat('#,##0', 'es_CO');
final _date = DateFormat('d MMM yyyy, HH:mm', 'es_CO');
// Dólares con centavos y la puntuación colombiana: «US$ 1.234,50».
final _usd = NumberFormat('#,##0.00', 'es_CO');

String formatCop(num value) => '\$ ${_number.format(value)}';
String formatUsd(num value) => 'US\$ ${_usd.format(value)}';

/// Texto «≈ US$ 34,20» para currentPriceUsd, o null si el Gateway no tiene tasa de cambio.
String? approxUsd(Object? value) => value is num ? '≈ ${formatUsd(value)}' : null;
String formatDate(String value) {
  final date = DateTime.tryParse(value);
  return date == null ? value : _date.format(date.toLocal());
}
