from __future__ import annotations

import asyncio
import os
import uuid

import pytest
from adapter.biz.dal.db import create_database
from adapter.biz.dal.repos.runtime_session.repository import SqlRuntimeSessionRepository
from adapter.biz.dal.session import TxRunner
from adapter.biz.domain.runtime_session.entity import (
    Message,
    RuntimeSession,
    TurnStatus,
    UniversalEvent,
)
from adapter.biz.domain.runtime_session.errors import ContextVersionConflict
from adapter.biz.service.runtime_session.command import RegisterRuntimeSession, SubmitTurn
from adapter.biz.service.runtime_session.service import RuntimeSessionService
from adapter.infra.migrations import migrate_database
from sqlalchemy import text


class FailingSubmissionRepository(SqlRuntimeSessionRepository):
    async def save_submission(self, session: RuntimeSession) -> None:
        raise RuntimeError("injected submission failure")


@pytest.mark.asyncio
async def test_postgresql_repository_persists_idempotent_registration() -> None:
    database_url = os.environ.get("MEDIA_AGENTS_TEST_DB_URL")
    if not database_url:
        pytest.skip("MEDIA_AGENTS_TEST_DB_URL is required for PostgreSQL DAL integration")
    await migrate_database(database_url)
    engine, session_factory = create_database(database_url)
    service = RuntimeSessionService(TxRunner(session_factory), SqlRuntimeSessionRepository())
    session_id = f"dal-{uuid.uuid4()}"
    command = RegisterRuntimeSession(session_id, 7, "dal:context:v7")
    try:
        created = await service.register(command)
        repeated = await service.register(command)
        fetched = await service.get(session_id)

        assert repeated == created
        assert fetched == created
        with pytest.raises(ContextVersionConflict):
            await service.register(RegisterRuntimeSession(session_id, 8, "dal:context:v8"))
    finally:
        async with engine.begin() as connection:
            await connection.execute(
                text("DELETE FROM media_agents.runtime_sessions WHERE session_id = :session_id"),
                {"session_id": session_id},
            )
        await engine.dispose()


@pytest.mark.asyncio
async def test_postgresql_serializes_concurrent_turn_submissions() -> None:
    database_url = os.environ.get("MEDIA_AGENTS_TEST_DB_URL")
    if not database_url:
        pytest.skip("MEDIA_AGENTS_TEST_DB_URL is required for PostgreSQL DAL integration")
    await migrate_database(database_url)
    engine, session_factory = create_database(database_url)
    service = RuntimeSessionService(TxRunner(session_factory), SqlRuntimeSessionRepository())
    session_id = f"fifo-{uuid.uuid4()}"
    await service.register(RegisterRuntimeSession(session_id, 1, "dal:context:v1"))
    try:
        commands = [
            SubmitTurn(session_id, f"key-{index}", 1, {"text": str(index)}) for index in range(8)
        ]
        turns = await asyncio.gather(*(service.submit_turn(command) for command in commands))
        repeated = await service.submit_turn(commands[0])

        assert repeated.turn_id == turns[0].turn_id
        assert sorted(turn.enqueue_sequence for turn in turns) == list(range(1, 9))
        assert sum(turn.status.value == "running" for turn in turns) == 1
        async with engine.connect() as connection:
            counts = (
                await connection.execute(
                    text(
                        "SELECT (SELECT count(*) FROM media_agents.turns WHERE session_id=:id), "
                        "(SELECT count(*) FROM media_agents.messages WHERE session_id=:id)"
                    ),
                    {"id": session_id},
                )
            ).one()
        assert counts == (8, 8)
        running = next(turn for turn in turns if turn.status.value == "running")
        completed = await service.finalize_turn(session_id, running.turn_id, TurnStatus.COMPLETED)
        assert completed.next_turn is not None
        attached = await service.attach_runtime(
            session_id, completed.next_turn.turn_id, "runtime-dal-1"
        )
        assert attached.runtime_session_id == "runtime-dal-1"
        failed = await service.finalize_turn(
            session_id,
            completed.next_turn.turn_id,
            TurnStatus.FAILED,
            error_class="InjectedFailure",
        )
        assert failed.next_turn is None
        assert (await service.get(session_id)).status.value == "paused"
        events = await service.replay_events(session_id, 0, limit=100)
        assert [event.sequence for event in events] == list(range(1, len(events) + 1))
        assert [
            event.sequence
            for event in await service.replay_events(session_id, events[-2].sequence, limit=100)
        ] == [events[-1].sequence]
    finally:
        async with engine.begin() as connection:
            await connection.execute(
                text("DELETE FROM media_agents.universal_events WHERE session_id=:id"),
                {"id": session_id},
            )
            await connection.execute(
                text("DELETE FROM media_agents.messages WHERE session_id=:id"), {"id": session_id}
            )
            await connection.execute(
                text("DELETE FROM media_agents.turns WHERE session_id=:id"), {"id": session_id}
            )
            await connection.execute(
                text("DELETE FROM media_agents.runtime_sessions WHERE session_id=:id"),
                {"id": session_id},
            )
        await engine.dispose()


@pytest.mark.asyncio
async def test_postgresql_rolls_back_turn_and_message_together() -> None:
    database_url = os.environ.get("MEDIA_AGENTS_TEST_DB_URL")
    if not database_url:
        pytest.skip("MEDIA_AGENTS_TEST_DB_URL is required for PostgreSQL DAL integration")
    await migrate_database(database_url)
    engine, session_factory = create_database(database_url)
    normal = RuntimeSessionService(TxRunner(session_factory), SqlRuntimeSessionRepository())
    failing = RuntimeSessionService(TxRunner(session_factory), FailingSubmissionRepository())
    session_id = f"rollback-{uuid.uuid4()}"
    await normal.register(RegisterRuntimeSession(session_id, 1, "dal:context:v1"))
    try:
        with pytest.raises(RuntimeError, match="injected"):
            await failing.submit_turn(SubmitTurn(session_id, "key", 1, {"text": "rollback"}))
        async with engine.connect() as connection:
            counts = (
                await connection.execute(
                    text(
                        "SELECT (SELECT count(*) FROM media_agents.turns WHERE session_id=:id), "
                        "(SELECT count(*) FROM media_agents.messages WHERE session_id=:id)"
                    ),
                    {"id": session_id},
                )
            ).one()
        assert counts == (0, 0)
    finally:
        async with engine.begin() as connection:
            await connection.execute(
                text("DELETE FROM media_agents.runtime_sessions WHERE session_id=:id"),
                {"id": session_id},
            )
        await engine.dispose()


@pytest.mark.asyncio
async def test_postgresql_persists_agent_request_and_idempotent_response() -> None:
    database_url = os.environ.get("MEDIA_AGENTS_TEST_DB_URL")
    if not database_url:
        pytest.skip("MEDIA_AGENTS_TEST_DB_URL is required for PostgreSQL DAL integration")
    await migrate_database(database_url)
    engine, session_factory = create_database(database_url)
    service = RuntimeSessionService(TxRunner(session_factory), SqlRuntimeSessionRepository())
    session_id = f"request-{uuid.uuid4()}"
    await service.register(RegisterRuntimeSession(session_id, 1, "dal:context:v1"))
    turn = await service.submit_turn(SubmitTurn(session_id, "request-key", 1, {"message": "hi"}))
    try:
        opened = await service.open_agent_request(
            session_id,
            turn.turn_id,
            "permission",
            {"options": [{"option_id": "allow-once"}]},
        )
        first = await service.resolve_agent_request(
            session_id,
            turn.turn_id,
            opened.request.request_id,
            {"option_id": "allow-once"},
        )
        repeated = await service.resolve_agent_request(
            session_id,
            turn.turn_id,
            opened.request.request_id,
            {"option_id": "allow-once"},
        )
        assert first.request.status.value == "resolved"
        assert repeated.event is None
        assert [event.event_type for event in await service.replay_events(session_id, 0)][-2:] == [
            "agent.requested",
            "agent.request.resolved",
        ]
    finally:
        async with engine.begin() as connection:
            for table in ("agent_requests", "universal_events", "messages", "turns"):
                await connection.execute(
                    text(f"DELETE FROM media_agents.{table} WHERE session_id=:id"),
                    {"id": session_id},
                )
            await connection.execute(
                text("DELETE FROM media_agents.runtime_sessions WHERE session_id=:id"),
                {"id": session_id},
            )
        await engine.dispose()


@pytest.mark.asyncio
async def test_postgresql_foreground_receipt_atomic_replay_and_terminal_fence() -> None:
    import json

    from adapter.biz.domain.runtime_session.errors import InvalidTurn
    from adapter.biz.domain.runtime_session.runtime_event import normalize_tool_result

    database_url = os.environ.get("MEDIA_AGENTS_TEST_DB_URL")
    if not database_url:
        pytest.skip("MEDIA_AGENTS_TEST_DB_URL is required")
    await migrate_database(database_url)
    engine, factory = create_database(database_url)
    service = RuntimeSessionService(TxRunner(factory), SqlRuntimeSessionRepository())
    sid, token, cid = str(uuid.uuid4()), str(uuid.uuid4()), str(uuid.uuid4())
    await service.register(RegisterRuntimeSession(sid, 1, "receipt:test"))
    turn = await service.submit_turn(SubmitTurn(sid, "parent", 1, {"text": "delegate"}))
    marker = {
        "protocol_version": 1,
        "receipt_id": token,
        "call_id": cid,
        "result_revision": 1,
        "parent_session_id": sid,
        "parent_turn_id": turn.turn_id,
    }
    output = json.dumps(
        {
            "call_id": cid,
            "result_revision": 1,
            "_platform_delivery_receipt": marker,
            "result": "x" * 100000,
        }
    )
    raw: dict[str, object] = {
        "type": "item.completed",
        "item": {
            "kind": "tool_result",
            "item_id": "receipt-tool",
            "content": [{"type": "tool_result", "output": output, "call_id": "mcp-1"}],
        },
    }
    normalized = normalize_tool_result(raw, 512)
    try:
        assert (await service.delivery_receipt(sid, turn.turn_id, token))["status"] == "pending"

        class FailingReceiptRepository(SqlRuntimeSessionRepository):
            async def add_event(
                self, session: RuntimeSession, event: UniversalEvent, message: Message | None = None
            ) -> None:
                await super().add_event(session, event, message)
                if event.payload.get("delivery_receipts"):
                    raise RuntimeError("receipt transaction failure")

        failing = RuntimeSessionService(TxRunner(factory), FailingReceiptRepository())
        with pytest.raises(RuntimeError, match="receipt transaction failure"):
            await failing.persist_runtime_event(sid, turn.turn_id, normalized)
        assert (await service.delivery_receipt(sid, turn.turn_id, token))["status"] == "pending"
        assert len(await service.list_messages(sid)) == 1
        event = await service.persist_runtime_event(sid, turn.turn_id, normalized)
        # New connection pool and service reproduce the immutable proof.
        engine2, factory2 = create_database(database_url)
        try:
            restarted = RuntimeSessionService(TxRunner(factory2), SqlRuntimeSessionRepository())
            proof = await restarted.delivery_receipt(sid, turn.turn_id, token)
            assert proof["event_id"] == event.event_id and proof["status"] == "recorded"
            messages = await restarted.list_messages(sid)
            assert len(messages) == 2 and messages[-1].role == "tool"
            await service.finalize_turn(sid, turn.turn_id, TurnStatus.COMPLETED)
            assert (await restarted.delivery_receipt(sid, turn.turn_id, token))[
                "status"
            ] == "recorded"
            assert (await restarted.delivery_receipt(sid, turn.turn_id, str(uuid.uuid4())))[
                "status"
            ] == "closed"
            with pytest.raises(InvalidTurn, match="late Runtime event"):
                await restarted.persist_runtime_event(sid, turn.turn_id, normalized)
            # Concurrent terminal commit and tool-result arrival serialize on
            # the same Session lock. There is no closed proof followed by a receipt.
            for index in range(8):
                next_turn = await service.submit_turn(
                    SubmitTurn(sid, f"race-{index}", 1, {"text": "delegate"})
                )
                next_token = str(uuid.uuid4())
                next_marker = {
                    **marker,
                    "receipt_id": next_token,
                    "parent_turn_id": next_turn.turn_id,
                }
                next_output = json.dumps(
                    {
                        "call_id": cid,
                        "result_revision": 1,
                        "_platform_delivery_receipt": next_marker,
                    }
                )
                next_payload = normalize_tool_result(
                    {
                        "type": "item.completed",
                        "item": {
                            "kind": "tool_result",
                            "item_id": f"race-{index}",
                            "content": [
                                {
                                    "type": "tool_result",
                                    "call_id": f"mcp-{index}",
                                    "output": next_output,
                                }
                            ],
                        },
                    }
                )
                written, finalized = await asyncio.gather(
                    service.persist_runtime_event(sid, next_turn.turn_id, next_payload),
                    restarted.finalize_turn(sid, next_turn.turn_id, TurnStatus.COMPLETED),
                    return_exceptions=True,
                )
                assert not isinstance(finalized, BaseException)
                boundary = await restarted.delivery_receipt(sid, next_turn.turn_id, next_token)
                if isinstance(written, InvalidTurn):
                    assert boundary["status"] == "closed"
                else:
                    assert not isinstance(written, BaseException)
                    assert boundary["status"] == "recorded"
        finally:
            await engine2.dispose()
    finally:
        async with engine.begin() as db:
            for table in ("universal_events", "messages", "turns", "runtime_sessions"):
                await db.execute(
                    text(f"DELETE FROM media_agents.{table} WHERE session_id=:sid"), {"sid": sid}
                )
        await engine.dispose()
