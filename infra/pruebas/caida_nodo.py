#!/usr/bin/env python3
"""Prueba de caída de un nodo, en el clúster local (kind) o en AWS (EKS).

Manda lecturas seguidas por la entrada (WAF → proxy → gateway → balanceador →
catálogo), tumba un nodo a mitad de la prueba y mide cuánto tiempo hubo fallos.
Si el nodo es de datos, además escribe sin parar (recargas de 1 peso con el
código promocional) y al final comprueba que el saldo subió exactamente lo que
el sistema confirmó: ninguna escritura aceptada se pierde al cambiar de primaria.

Uso:
  python3 infra/pruebas/caida_nodo.py app-1 normal      # kind: docker stop (apagado ordenado)
  python3 infra/pruebas/caida_nodo.py app-2 golpe       # kind: docker kill (corte de luz)
  python3 infra/pruebas/caida_nodo.py data-1 aws        # EKS: su grupo de nodos baja a 0 (ordenado)
  python3 infra/pruebas/caida_nodo.py data-1 aws-golpe  # EKS: se termina la máquina (corte de luz)

Variables de entorno:
  PUJAZ_URL      entrada (por defecto https://localhost:8080; en AWS la imprime infra/aws.sh estado)
  PUJAZ_DESPUES  segundos de tráfico después de la caída (por defecto 60; 180 para nodos de datos)
  PUJAZ_CLUSTER  nombre del clúster EKS (por defecto pujaz)

Al final vuelve a encender el nodo (en aws-golpe lo reemplaza solo el grupo de nodos).
Solo usa la biblioteca estándar; en AWS necesita la CLI de AWS y kubectl conectados.
"""
import json
import os
import ssl
import subprocess
import sys
import threading
import time
import urllib.error
import urllib.request

BASE = os.environ.get("PUJAZ_URL", "https://localhost:8080").rstrip("/")
URL = BASE + "/graphql"
CLUSTER = os.environ.get("PUJAZ_CLUSTER", "pujaz")
LECTURA = {"query": "{ items { id } }"}
NODOS_KIND = {"app-1": "pujaz-worker", "app-2": "pujaz-worker2", "data-1": "pujaz-worker3", "data-2": "pujaz-worker4"}
MODOS = ("normal", "golpe", "aws", "aws-golpe")
# El WAF limita /graphql a 10 peticiones/s por IP (seguridad del P3): la prueba
# se queda por debajo (lecturas + escrituras), para medir la caída y no ese límite.
HILOS = 4
PAUSA = 0.5  # s entre peticiones de cada hilo de lectura
PAUSA_ESCRITURA = 1.0  # s entre recargas
ANTES = 10  # s de tráfico antes de tumbar el nodo
LIMITE = 5  # s por petición
USUARIO = ("ana@correo.com", "12345678")  # docs/pruebas/credenciales_prueba.md
PROMO = "PROMO2026"

contexto = ssl.create_default_context()
contexto.check_hostname = False
contexto.verify_mode = ssl.CERT_NONE  # el certificado es autofirmado

resultados = []  # (inicio relativo, duración, ok, detalle)
escrituras = {"confirmadas": 0, "fallidas": 0}
candado = threading.Lock()


def graphql(cuerpo, token=None):
    cabeceras = {"Content-Type": "application/json", "User-Agent": "pujaz-prueba-caida"}
    if token:
        cabeceras["Authorization"] = "Bearer " + token
    req = urllib.request.Request(URL, data=json.dumps(cuerpo).encode(), method="POST", headers=cabeceras)
    with urllib.request.urlopen(req, timeout=LIMITE, context=contexto) as r:
        datos = json.loads(r.read())
    if datos.get("errors"):
        raise RuntimeError(str(datos["errors"])[:80])
    return datos["data"]


def una(t0):
    inicio = time.monotonic()
    try:
        graphql(LECTURA)
        ok, detalle = True, ""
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


def escribir(token, fin):
    while time.monotonic() < fin:
        inicio = time.monotonic()
        try:
            graphql({"query": "mutation($p: String!) { deposit(amount: 1, promoCode: $p) { available } }",
                     "variables": {"p": PROMO}}, token)
            clave = "confirmadas"
        except Exception:  # noqa: BLE001 — sin confirmación: no se cuenta como hecha
            clave = "fallidas"
        with candado:
            escrituras[clave] += 1
        time.sleep(max(0.0, PAUSA_ESCRITURA - (time.monotonic() - inicio)))


def saldo(token):
    return graphql({"query": "{ wallet { available } }"}, token)["wallet"]["available"]


def comando(*args):
    return subprocess.run(list(args), check=True, capture_output=True, text=True).stdout.strip()


def grupo_de_nodos(nodo):
    grupos = json.loads(comando("aws", "eks", "list-nodegroups", "--cluster-name", CLUSTER, "--output", "json"))["nodegroups"]
    for g in grupos:
        if g == nodo or g.startswith(nodo + "-"):
            return g
    sys.exit(f"No encontré el grupo de nodos de {nodo} en {grupos}")


def escalar(grupo, n):
    comando("aws", "eks", "update-nodegroup-config", "--cluster-name", CLUSTER, "--nodegroup-name", grupo,
            "--scaling-config", f"minSize={n},maxSize=1,desiredSize={n}")


def tumbar(nodo, modo):
    """Tumba el nodo y devuelve cómo volver a encenderlo."""
    if modo in ("normal", "golpe"):
        contenedor = NODOS_KIND[nodo]
        comando("docker", "stop" if modo == "normal" else "kill", contenedor)
        return lambda: comando("docker", "start", contenedor)
    if modo == "aws":
        grupo = grupo_de_nodos(nodo)
        escalar(grupo, 0)
        return lambda: escalar(grupo, 1)
    # aws-golpe: se termina la máquina sin aviso; el grupo de nodos pone otra.
    proveedor = comando("kubectl", "get", "nodes", "-l", f"pujaz/nodo={nodo}", "-o", "jsonpath={.items[0].spec.providerID}")
    instancia = proveedor.rsplit("/", 1)[-1]
    comando("aws", "ec2", "terminate-instances", "--instance-ids", instancia)
    return lambda: None


def main():
    if len(sys.argv) != 3 or sys.argv[1] not in NODOS_KIND or sys.argv[2] not in MODOS:
        print(__doc__)
        sys.exit(2)
    nodo, modo = sys.argv[1], sys.argv[2]
    datos = nodo.startswith("data")
    despues = int(os.environ.get("PUJAZ_DESPUES", "180" if datos else "60"))

    token = inicial = None
    hilos_lectura = HILOS
    if datos:
        hilos_lectura = HILOS - 1  # deja lugar a las escrituras dentro del límite del WAF
        token = graphql({"query": "mutation($e: String!, $c: String!) { login(email: $e, password: $c) { token } }",
                         "variables": {"e": USUARIO[0], "c": USUARIO[1]}})["login"]["token"]
        inicial = saldo(token)
        print(f"saldo inicial de {USUARIO[0]}: {inicial:,.0f}")

    t0 = time.monotonic()
    fin = t0 + ANTES + despues
    hilos = [threading.Thread(target=trafico, args=(t0, fin)) for _ in range(hilos_lectura)]
    if datos:
        hilos.append(threading.Thread(target=escribir, args=(token, fin)))
    for h in hilos:
        h.start()

    time.sleep(ANTES)
    apagado = time.monotonic() - t0
    encender = tumbar(nodo, modo)
    print(f"{apagado:5.1f} s  {nodo} tumbado ({modo})")

    for h in hilos:
        h.join()
    encender()
    print(f"{nodo}: pedido volver a encender" if modo != "aws-golpe" else f"{nodo}: el grupo de nodos pone otra máquina")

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

    if datos:
        final = None
        for _ in range(30):  # la billetera puede tardar en volver a responder
            try:
                final = saldo(token)
                break
            except Exception:  # noqa: BLE001
                time.sleep(5)
        print(f"\nrecargas confirmadas: {escrituras['confirmadas']}  sin confirmar: {escrituras['fallidas']}")
        if final is None:
            print("no se pudo leer el saldo final")
        else:
            subio = final - inicial
            print(f"saldo final: {final:,.0f}  (subió {subio:,.0f})")
            if subio == escrituras["confirmadas"]:
                print("OK: el saldo subió exactamente lo confirmado; no se perdió ninguna escritura")
            elif subio > escrituras["confirmadas"]:
                print("OK: no se perdió nada confirmado (algunas sin respuesta sí alcanzaron a guardarse)")
            else:
                print(f"PÉRDIDA: faltan {escrituras['confirmadas'] - subio:,.0f} recargas confirmadas")

    # por segundo, para graficar o pegar en el informe
    print("\nsegundo  ok  fallos")
    for s in range(int(ANTES + despues)):
        en = [r for r in resultados if s <= r[0] < s + 1]
        malas = sum(1 for r in en if not r[2])
        if malas or abs(s - apagado) < 3:
            print(f"{s:7d} {len(en) - malas:3d} {malas:7d}")


if __name__ == "__main__":
    main()
