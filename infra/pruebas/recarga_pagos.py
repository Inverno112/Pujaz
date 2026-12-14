#!/usr/bin/env python3
"""Demostración del escenario de interoperabilidad: recarga de la billetera con la pasarela de
pagos (Rapyd por defecto, en sandbox).

Hace lo mismo que un postor en la web:
  1. Inicia sesión en Pujaz y pide una recarga (startTopup). La billetera abre el pago en la
     pasarela con la referencia de Pujaz y devuelve la URL de la página de pago.
  2. Tú pagas en esa página (se abre en el navegador) con una tarjeta de prueba del sandbox.
  3. Confirma la recarga en Pujaz (confirmTopup) con la referencia. La billetera le pregunta a la
     pasarela por el pago y solo acredita si está aprobado, es de esa recarga y el monto coincide.
  4. Confirma otra vez, para mostrar que el saldo no se acredita dos veces.

Uso (con el sistema arriba y las llaves de la pasarela en .env):
  python3 infra/pruebas/recarga_pagos.py aprobada     # pagar con una tarjeta que se aprueba
  python3 infra/pruebas/recarga_pagos.py rechazada    # pagar con una que se rechaza

Variables opcionales: PUJAZ_URL (por defecto https://localhost:8080/graphql), PUJAZ_EMAIL,
PUJAZ_PASSWORD y MONTO (pesos). Solo usa la biblioteca estándar y nunca ve las llaves.
"""
import json
import os
import ssl
import sys
import time
import urllib.error
import urllib.request
import webbrowser

PUJAZ = os.environ.get("PUJAZ_URL", "https://localhost:8080/graphql")
EMAIL = os.environ.get("PUJAZ_EMAIL", "ana@correo.com")
PASSWORD = os.environ.get("PUJAZ_PASSWORD", "12345678")
MONTO = int(os.environ.get("MONTO", "20000"))

# El certificado local de Pujaz es autofirmado (mkcert): solo se omite la verificación hacia localhost.
LOCAL = ssl._create_unverified_context() if "localhost" in PUJAZ or "127.0.0.1" in PUJAZ else None


def graphql(query, variables, token=None):
    req = urllib.request.Request(PUJAZ, data=json.dumps({"query": query, "variables": variables}).encode(), method="POST")
    req.add_header("Content-Type", "application/json")
    if token:
        req.add_header("Authorization", "Bearer " + token)
    try:
        with urllib.request.urlopen(req, timeout=20, context=LOCAL) as res:
            r = json.loads(res.read())
    except urllib.error.HTTPError as e:
        sys.exit(f"{PUJAZ} respondió {e.code}: {e.read().decode()[:400]}")
    if r.get("errors"):
        sys.exit("Pujaz respondió un error: " + json.dumps(r["errors"], ensure_ascii=False))
    return r["data"]


CONFIRMAR = """mutation ($ref: String!) {
  confirmTopup(reference: $ref) { topup { reference amount status reason } wallet { available } }
}"""


def main():
    caso = sys.argv[1] if len(sys.argv) > 1 else "aprobada"
    if caso not in ("aprobada", "rechazada"):
        sys.exit("Uso: recarga_pagos.py aprobada|rechazada")

    token = graphql("mutation ($e: String!, $p: String!) { login(email: $e, password: $p) { token } }",
                    {"e": EMAIL, "p": PASSWORD})["login"]["token"]
    antes = graphql("{ wallet { available } }", {}, token)["wallet"]["available"]
    print(f"1. Saldo disponible antes: $ {antes:,.0f}")

    checkout = graphql("mutation ($m: Float!) { startTopup(amount: $m) { reference checkoutUrl } }",
                       {"m": MONTO}, token)["startTopup"]
    ref = checkout["reference"]
    print(f"2. Recarga pendiente {ref} por $ {MONTO:,.0f}. Página de pago:\n   {checkout['checkoutUrl']}")
    webbrowser.open(checkout["checkoutUrl"])
    input(f"3. Paga en esa página con una tarjeta {'aprobada' if caso == 'aprobada' else 'rechazada'} del sandbox y pulsa Enter... ")

    for _ in range(15):  # la pasarela puede tardar unos segundos en cerrar el pago
        r = graphql(CONFIRMAR, {"ref": ref}, token)["confirmTopup"]
        if r["topup"]["status"] != "PENDING":
            break
        time.sleep(2)
    print(f"4. Confirmación: {r['topup']['status']}" + (f" · {r['topup']['reason']}" if r["topup"]["reason"] else ""))
    print(f"   Saldo disponible después: $ {r['wallet']['available']:,.0f}")

    otra = graphql(CONFIRMAR, {"ref": ref}, token)["confirmTopup"]
    print(f"5. Confirmar otra vez: {otra['topup']['status']}, saldo $ {otra['wallet']['available']:,.0f} (no cambia)")

    esperado = antes + MONTO if caso == "aprobada" else antes
    ok = r["wallet"]["available"] == esperado and otra["wallet"]["available"] == esperado
    print("Resultado:", "cumple" if ok else f"NO cumple: se esperaba $ {esperado:,.0f}")
    sys.exit(0 if ok else 1)


if __name__ == "__main__":
    main()
