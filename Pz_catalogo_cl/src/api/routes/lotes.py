import re
from pathlib import Path

from fastapi import APIRouter, HTTPException
from fastapi.responses import FileResponse

# Fotos de las piezas de ejemplo (rutas /lotes/<archivo> guardadas en el campo images).
# Solo se sirven las fotos semilla que vienen en la imagen del contenedor; las fotos
# subidas por usuarios y su validador quedan fuera de este alcance.
CARPETA_LOTES = Path(__file__).resolve().parents[3] / "static" / "lotes"

# Solo nombres simples: sin carpetas, sin "..", y con extensión de imagen.
NOMBRE_VALIDO = re.compile(r"^[a-z0-9-]+\.(jpg|jpeg|png|webp)$")

TIPOS = {"jpg": "image/jpeg", "jpeg": "image/jpeg", "png": "image/png", "webp": "image/webp"}

router = APIRouter(prefix="/lotes", tags=["lotes"])


@router.api_route("/{archivo}", methods=["GET", "HEAD"])
def foto_de_lote(archivo: str):
    coincidencia = NOMBRE_VALIDO.match(archivo)
    if not coincidencia:
        raise HTTPException(status_code=404, detail="Foto no encontrada")
    ruta = CARPETA_LOTES / archivo
    if not ruta.is_file():
        raise HTTPException(status_code=404, detail="Foto no encontrada")
    return FileResponse(
        ruta,
        media_type=TIPOS[coincidencia.group(1)],
        headers={"Cache-Control": "public, max-age=86400"},
    )
