#!/usr/bin/env python3
"""Prueba de caída de un nodo app en el clúster local.

Manda lecturas seguidas por la entrada (HAProxy → WAF → proxy → gateway →
balanceador → catálogo), apaga un nodo app a mitad de la prueba y mide cuánto
tiempo hubo fallos.

Uso:
  python3 infra/pruebas/caida_nodo.py app-1 normal   # docker stop (apagado ordenado)
  python3 infra/pruebas/caida_nodo.py app-2 golpe    # docker kill (corte de luz)

Al final vuelve a encender el nodo. Solo usa la biblioteca estándar.
"""
import json
import ssl
import subprocess
import sys
import threading
import time
import urllib.error
import urllib.request

URL = "https://localhost:8080/graphql"
CONSULTA = json.dumps({"query": "{ items { id } }"}).encode()
NODOS = {"app-1": "pujaz-worker", "app-2": "pujaz-worker2"}
# El WAF limita /graphql a 10 peticiones/s por IP (seguridad del P3): la prueba
# se queda en unas 8/s en total, para medir la caída y no ese límite.
HILOS = 4
PAUSA = 0.5  # s entre peticiones de cada hilo
ANTES = 10  # s de tráfico antes de apagar el nodo
DESPUES = 60  # s de tráfico después
LIMITE = 5  # s por petición

contexto = ssl.create_default_context()
contexto.check_hostname = False
contexto.verify_mode = ssl.CERT_NONE  # el certificado local es autofirmado

resultados = []  # (inicio relativo, duración, ok, detalle)
candado = threading.Lock()


def una(t0):
    inicio = time.monotonic()
    req = urllib.request.Request(URL, data=CONSULTA, method="POST", headers={
        "Content-Type": "application/json",
        "User-Agent": "pujaz-prueba-caida",
    })
    try:
        with urllib.request.urlopen(req, timeout=LIMITE, context=contexto) as r:
            cuerpo = json.loads(r.read())
            ok = r.status == 200 and not cuerpo.get("errors")
            detalle = "" if ok else str(cuerpo.get("errors"))[:80]
    except urllib.error.HTTPError as e:
        ok, detalle = False, f"HTTP {e.code}"
    except Exception as e:  # noqa: BLE001 — cualquier falla cuenta
        ok, detalle = False, type(e).__name__ + ": " + str(e)[:80]
    with candado:
        resultados.append((inicio - t0, time.monotonic() - inicio, ok, detalle))


def trafico(t0, fin):
    while time.monotonic() < fin:
        inicio = time.monotonic()
        una(t0)
        time.sleep(max(0.0, PAUSA - (time.monotonic() - inicio)))


def main():
    if len(sys.argv) != 3 or sys.argv[1] not in NODOS or sys.argv[2] not in ("normal", "golpe"):
        print(__doc__)
        sys.exit(2)
    nodo, modo = NODOS[sys.argv[1]], sys.argv[2]

    t0 = time.monotonic()
    fin = t0 + ANTES + DESPUES
    hilos = [threading.Thread(target=trafico, args=(t0, fin)) for _ in range(HILOS)]
    for h in hilos:
        h.start()

    time.sleep(ANTES)
    comando = ["docker", "stop", nodo] if modo == "normal" else ["docker", "kill", nodo]
    apagado = time.monotonic() - t0
    print(f"{apagado:5.1f} s  {' '.join(comando)}")
    subprocess.run(comando, check=True, capture_output=True)

    for h in hilos:
        h.join()
    subprocess.run(["docker", "start", nodo], check=True, capture_output=True)
    print(f"{nodo} encendido de nuevo")

    resultados.sort()
    fallos = [r for r in resultados if not r[2]]
    lentas = [r for r in resultados if r[2] and r[1] > 1]
    print(f"\npeticiones: {len(resultados)}  fallos: {len(fallos)}  lentas (>1 s): {len(lentas)}")
    if fallos:
        primero, ultimo = fallos[0][0], fallos[-1][0] + fallos[-1][1]
        print(f"fallos entre {primero:.1f} s y {ultimo:.1f} s → ventana de {ultimo - primero:.1f} s")
        # tramo más largo sin ninguna respuesta buena
        peor, desde = 0.0, None
        for inicio, dur, ok, _ in resultados:
            if not ok and desde is None:
                desde = inicio
            elif ok and desde is not None:
                peor, desde = max(peor, inicio - desde), None
        if desde is not None:
            peor = max(peor, resultados[-1][0] - desde)
        print(f"tramo más largo sin respuestas buenas: {peor:.1f} s")
        tipos = {}
        for f in fallos:
            clave = f[3].split(":")[0]
            tipos[clave] = tipos.get(clave, 0) + 1
        print("tipos de falla:", tipos)
    else:
        print("sin fallos")
    if any(f[3] == "HTTP 429" for f in fallos):
        print("AVISO: hubo 429 del WAF; la prueba superó su límite y no mide solo la caída")
    if lentas:
        print(f"la más lenta: {max(r[1] for r in lentas):.1f} s")

    # por segundo, para graficar o pegar en el informe
    print("\nsegundo  ok  fallos")
    for s in range(int(ANTES + DESPUES)):
        en = [r for r in resultados if s <= r[0] < s + 1]
        malas = sum(1 for r in en if not r[2])
        if malas or abs(s - apagado) < 3:
            print(f"{s:7d} {len(en) - malas:3d} {malas:7d}")


if __name__ == "__main__":
    main()
