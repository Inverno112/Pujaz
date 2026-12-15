from fastapi.testclient import TestClient

from src.main import app
from src.api.routes.lotes import CARPETA_LOTES

client = TestClient(app)


def test_sirve_una_foto_semilla():
    response = client.get("/lotes/reloj-vintage.jpg")
    assert response.status_code == 200
    assert response.headers["content-type"] == "image/jpeg"
    assert int(response.headers["content-length"]) == (CARPETA_LOTES / "reloj-vintage.jpg").stat().st_size
    assert response.content[:3] == b"\xff\xd8\xff"  # cabecera de un JPEG
    assert "max-age" in response.headers["cache-control"]
    assert "etag" in response.headers and "last-modified" in response.headers


def test_head_responde_cabeceras_sin_cuerpo():
    response = client.head("/lotes/porsche-911.jpg")
    assert response.status_code == 200
    assert response.headers["content-type"] == "image/jpeg"
    assert response.content == b""


def test_foto_que_no_existe_da_404():
    assert client.get("/lotes/no-existe.jpg").status_code == 404


def test_nombres_invalidos_dan_404():
    for nombre in ["CREDITOS.md", "Reloj.jpg", "reloj.gif", "..%2Fsrc%2Fmain.py", "...jpg", ".jpg", "a_b.jpg"]:
        assert client.get(f"/lotes/{nombre}").status_code == 404, nombre


def test_no_hay_listado_de_la_carpeta():
    assert client.get("/lotes/").status_code == 404
    assert client.get("/lotes").status_code == 404


def test_no_sale_de_la_carpeta():
    assert client.get("/lotes/../src/main.py").status_code == 404
    assert client.get("/lotes/%2e%2e/src/main.py").status_code == 404


def test_solo_lectura():
    assert client.post("/lotes/reloj-vintage.jpg").status_code == 405
