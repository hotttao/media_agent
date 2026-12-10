"""Local-only combination-test fixture using the production Runtime service and DAL.

No inference is involved. Fixture operations replace only the ACP provider boundary;
receipt persistence, terminal fencing and the read API are production code.
"""

from __future__ import annotations

import json
import os
from contextlib import asynccontextmanager

import uvicorn
from fastapi import FastAPI
from sqlalchemy import text

from adapter.biz.api.v1.routes.runtime_session.router import (
    build_runtime_session_router,
)
from adapter.biz.dal.db import create_database
from adapter.biz.dal.repos.runtime_session.repository import SqlRuntimeSessionRepository
from adapter.biz.dal.session import TxRunner
from adapter.biz.domain.runtime_session.entity import TurnStatus
from adapter.biz.domain.runtime_session.runtime_event import normalize_tool_result
from adapter.biz.service.runtime_session.command import (
    RegisterRuntimeSession,
    SubmitTurn,
)
from adapter.biz.service.runtime_session.service import RuntimeSessionService
from adapter.infra.migrations import migrate_database

url = os.environ["MEDIA_AGENTS_TEST_DB_URL"]


@asynccontextmanager
async def lifespan(app: FastAPI):
    await migrate_database(url)
    engine, factory = create_database(url)
    app.state.runtime_session_service = RuntimeSessionService(
        TxRunner(factory), SqlRuntimeSessionRepository()
    )
    owned: set[str] = set()
    app.state.owned_sessions = owned
    try:
        yield
    finally:
        async with engine.begin() as db:
            for sid in owned:
                for table in (
                    "universal_events",
                    "messages",
                    "turns",
                    "runtime_sessions",
                ):
                    await db.execute(
                        text(f"DELETE FROM media_agents.{table} WHERE session_id=:sid"),
                        {"sid": sid},
                    )
        await engine.dispose()


app = FastAPI(lifespan=lifespan)
app.include_router(build_runtime_session_router())


@app.get("/fixture/health")
async def health():
    return {"ready": True}


@app.post("/fixture/parent")
async def parent(body: dict):
    service = app.state.runtime_session_service
    sid = body["session_id"]
    app.state.owned_sessions.add(sid)
    await service.register(RegisterRuntimeSession(sid, 1, "receipt:fixture"))
    turn = await service.submit_turn(
        SubmitTurn(sid, body["request_key"], 1, {"text": "delegate"})
    )
    return {"turn_id": turn.turn_id}


@app.post("/fixture/result")
async def result(body: dict):
    service = app.state.runtime_session_service
    sid, tid = body["session_id"], body["turn_id"]
    raw = {
        "type": "item.completed",
        "item": {
            "item_id": "fixture-" + tid,
            "kind": "tool_result",
            "status": "completed",
            "content": [
                {
                    "type": "tool_result",
                    "call_id": "mcp-" + tid,
                    "output": json.dumps(body["payload"]),
                }
            ],
        },
    }
    event = await service.persist_runtime_event(
        sid, tid, normalize_tool_result(raw, 512)
    )
    return {"event_id": event.event_id}


@app.post("/fixture/finish")
async def finish(body: dict):
    service = app.state.runtime_session_service
    await service.finalize_turn(
        body["session_id"], body["turn_id"], TurnStatus.COMPLETED
    )
    return {"finished": True}


if __name__ == "__main__":
    uvicorn.run(
        app, host="127.0.0.1", port=int(os.environ.get("RECEIPT_FIXTURE_PORT", "32871"))
    )
