#!/usr/bin/env python3
"""Demostración del escenario de interoperabilidad: recarga de la billetera con Wompi (sandbox).

Hace lo mismo que un postor en la web, pero sin navegador:
  1. Inicia sesión en Pujaz y pide una recarga (startTopup): la billetera devuelve la
     referencia, el monto en centavos y la firma de integridad.
  2. Paga esa recarga en el sandbox de Wompi con un número Nequi de prueba, como lo haría
     el Web Checkout (en el navegador se puede pagar igual con las tarjetas de prueba).
  3. Confirma la recarga en Pujaz (confirmTopup) con el id de la transacción. La billetera
     le pregunta a Wompi por la transacción y solo acredita si salió APPROVED, la referencia
     es suya y el monto y la moneda coinciden.
  4. Confirma otra vez, para mostrar que el saldo no se acredita dos veces.

Uso (con el sistema arriba y las llaves de Wompi en .env):
  WOMPI_PUBLIC_KEY=pub_test_... python3 infra/pruebas/recarga_wompi.py aprobada
  WOMPI_PUBLIC_KEY=pub_test_... python3 infra/pruebas/recarga_wompi.py declinada

Variables opcionales: PUJAZ_URL (por defecto https://localhost:8080/graphql), PUJAZ_EMAIL,
PUJAZ_PASSWORD, MONTO (pesos) y WOMPI_API_URL. Solo usa la biblioteca estándar.
La llave pública es pública (va en el checkout); el script nunca usa la privada ni el secreto.
"""
import json
import os
import ssl
import sys
import time
import urllib.error
import urllib.request

PUJAZ = os.environ.get("PUJAZ_URL", "https://localhost:8080/graphql")
WOMPI = os.environ.get("WOMPI_API_URL", "https://sandbox.wompi.co/v1").rstrip("/")
EMAIL = os.environ.get("PUJAZ_EMAIL", "ana@correo.com")
PASSWORD = os.environ.get("PUJAZ_PASSWORD", "12345678")
MONTO = int(os.environ.get("MONTO", "50000"))
# Números Nequi de prueba del sandbox de Wompi (no necesitan tokenizar una tarjeta).
NEQUI = {"aprobada": "3991111111", "declinada": "3992222222"}

# El certificado local de Pujaz es autofirmado (mkcert): solo se omite la verificación hacia localhost.
LOCAL = ssl._create_unverified_context() if "localhost" in PUJAZ or "127.0.0.1" in PUJAZ else None


def pedir(url, cuerpo=None, token=None, contexto=None, encabezados=None):
    datos = None if cuerpo is None else json.dumps(cuerpo).encode()
    req = urllib.request.Request(url, data=datos, method="POST" if datos else "GET")
    req.add_header("Content-Type", "application/json")
    if token:
        req.add_header("Authorization", "Bearer " + token)
    for nombre, valor in (encabezados or {}).items():
        req.add_header(nombre, valor)
    try:
        with urllib.request.urlopen(req, timeout=20, context=contexto) as res:
            return json.loads(res.read())
    except urllib.error.HTTPError as e:
        sys.exit(f"{url} respondió {e.code}: {e.read().decode()[:400]}")


def graphql(query, variables, token=None):
    r = pedir(PUJAZ, {"query": query, "variables": variables}, token, LOCAL)
    if r.get("errors"):
        sys.exit("Pujaz respondió un error: " + json.dumps(r["errors"], ensure_ascii=False))
    return r["data"]


def pagar_en_wompi(llave, checkout, telefono):
    # Tokens de aceptación de la política de privacidad y del tratamiento de datos personales.
    comercio = pedir(f"{WOMPI}/merchants/info", encabezados={"x-merchant-public-key": llave})["data"]
    transaccion = {
        "acceptance_token": comercio["presigned_acceptance"]["acceptance_token"],
        "amount_in_cents": checkout["amountInCents"],
        "currency": checkout["currency"],
        "signature": checkout["signature"],
        "customer_email": EMAIL,
        "reference": checkout["reference"],
        "payment_method": {"type": "NEQUI", "phone_number": telefono},
    }
    autorizacion = comercio.get("presigned_personal_data_auth")
    if autorizacion:
        transaccion["accept_personal_auth"] = autorizacion["acceptance_token"]
    return pedir(f"{WOMPI}/transactions", transaccion, llave)["data"]["id"]


CONFIRMAR = """mutation ($tx: String!) {
  confirmTopup(transactionId: $tx) { topup { reference amount status reason } wallet { available } }
}"""


def main():
    caso = sys.argv[1] if len(sys.argv) > 1 else "aprobada"
    if caso not in NEQUI:
        sys.exit("Uso: recarga_wompi.py aprobada|declinada")
    llave = os.environ.get("WOMPI_PUBLIC_KEY", "")
    if not llave.startswith("pub_test_"):
        sys.exit("Define WOMPI_PUBLIC_KEY con la llave pública del sandbox (pub_test_...).")

    token = graphql("mutation ($e: String!, $p: String!) { login(email: $e, password: $p) { token } }",
                    {"e": EMAIL, "p": PASSWORD})["login"]["token"]
    antes = graphql("{ wallet { available } }", {}, token)["wallet"]["available"]
    print(f"1. Saldo disponible antes: $ {antes:,.0f}")

    checkout = graphql("""mutation ($m: Float!) {
      startTopup(amount: $m) { reference amountInCents currency publicKey signature checkoutUrl }
    }""", {"m": MONTO}, token)["startTopup"]
    print(f"2. Recarga pendiente {checkout['reference']} por {checkout['amountInCents']} centavos (firmada por la billetera)")

    tx = pagar_en_wompi(llave, checkout, NEQUI[caso])
    print(f"3. Pago Nequi de prueba ({caso}) en el sandbox de Wompi: transacción {tx}")

    for _ in range(20):  # Wompi tarda unos segundos en dejar la transacción en un estado final
        r = graphql(CONFIRMAR, {"tx": tx}, token)["confirmTopup"]
        if r["topup"]["status"] != "PENDING":
            break
        time.sleep(2)
    print(f"4. Confirmación: {r['topup']['status']}" + (f" · {r['topup']['reason']}" if r["topup"]["reason"] else ""))
    print(f"   Saldo disponible después: $ {r['wallet']['available']:,.0f}")

    otra = graphql(CONFIRMAR, {"tx": tx}, token)["confirmTopup"]
    print(f"5. Confirmar otra vez: {otra['topup']['status']}, saldo $ {otra['wallet']['available']:,.0f} (no cambia)")

    esperado = antes + MONTO if caso == "aprobada" else antes
    ok = r["wallet"]["available"] == esperado and otra["wallet"]["available"] == esperado
    print("Resultado:", "cumple" if ok else f"NO cumple: se esperaba $ {esperado:,.0f}")
    sys.exit(0 if ok else 1)


if __name__ == "__main__":
    main()
