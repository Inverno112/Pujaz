import asyncio
import logging
import os
from contextlib import asynccontextmanager, suppress

from fastapi import FastAPI, HTTPException
from redis.asyncio import Redis
from redis.asyncio.sentinel import Sentinel
from redis.exceptions import RedisError

from consumer import Consumer
import json

logging.basicConfig(level=logging.INFO, format="%(asctime)s %(levelname)s %(name)s: %(message)s")


def redis_client(env=os.environ):
    """Con REDIS_SENTINELS ("host:puerto,host:puerto") pregunta a Sentinel cuál es la principal y
    la sigue si cambia (copia en otro nodo, cambio automático). Sin esa variable se conecta directo
    a REDIS_HOST, como en Docker Compose."""
    timeouts = {"socket_connect_timeout": 3, "socket_timeout": 3}
    sentinels = [s.strip() for s in env.get("REDIS_SENTINELS", "").split(",") if s.strip()]
    if sentinels:
        hosts = [(h, int(p)) for h, _, p in (s.rpartition(":") for s in sentinels)]
        sentinel = Sentinel(hosts, sentinel_kwargs=timeouts)
        return sentinel.master_for(env.get("REDIS_MASTER", "notificaciones"), decode_responses=True, **timeouts)
    return Redis(host=env.get("REDIS_HOST", "pz-notificaciones-db"),
                 port=int(env.get("REDIS_PORT", "6379")), decode_responses=True, **timeouts)


@asynccontextmanager
async def lifespan(app):
    redis = redis_client()
    consumer = Consumer(redis, os.getenv("RABBITMQ_URL", "amqp://guest:guest@pz-eventos-mq:5672/"))
    app.state.redis = redis
    app.state.consumer = consumer
    task = asyncio.create_task(consumer.run())
    try:
        yield
    finally:
        task.cancel()
        with suppress(asyncio.CancelledError):
            await task
        await redis.aclose()


app = FastAPI(title="Pujaz Notificaciones", lifespan=lifespan)


@app.get("/healthz")
async def health():
    try:
        await app.state.redis.ping()
    except RedisError:
        raise HTTPException(503, "Redis no disponible") from None
    if not app.state.consumer.ready:
        raise HTTPException(503, "Consumidor RabbitMQ no disponible")
    return {"status": "ok"}


@app.get("/notificaciones/{user_id}")
async def notifications(user_id: int):
    if user_id <= 0:
        raise HTTPException(422, "user_id debe ser positivo")
    try:
        entries = await app.state.redis.lrange(f"notificaciones:{user_id}", 0, -1)
    except RedisError:
        raise HTTPException(503, "Redis no disponible") from None
    return [json.loads(entry) for entry in entries]
