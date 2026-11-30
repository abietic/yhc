"""Read-only comparison of native harness scoreboards and per-call receipts.

python -m scripts.terminal_bench.compare_runs --run YHC_ROOT --run DSH_ROOT \
    --reference-trajectory ATIF_JSON --output comparison.json

This accepts explicit local operator artifacts, never executes/imports them,
never queries a provider, and never changes financial or recovery authority.
"""

from __future__ import annotations

import argparse
from decimal import Decimal, InvalidOperation
import hashlib
import json
import math
from pathlib import Path
import re

from scripts.terminal_bench.budgeted_stream import Receipt
from scripts.terminal_bench.tool_feedback import _events, _lines, collect_tool_feedback


def atom(value):
    if not isinstance(value, str) or not re.fullmatch(r"[A-Za-z0-9_.:/-]{1,180}", value):
        raise ValueError("invalid evidence identifier")
    return value


def count(value):
    if type(value) is not int or value < 0:
        raise ValueError("invalid token or call counter")
    return value


def amount(value):
    if not isinstance(value, str):
        raise ValueError("money requires a decimal string")
    try:
        result = Decimal(value)
    except InvalidOperation as exc:
        raise ValueError("invalid amount") from exc
    if not result.is_finite() or result < 0:
        raise ValueError("invalid amount")
    return result


def seconds(value):
    if value is None:
        return None
    if type(value) not in (int, float) or not math.isfinite(value) or value < 0:
        raise ValueError("invalid duration")
    return value


def read_evidence_bytes(path):
    path = Path(path)
    if path.is_symlink() or not path.is_file():
        raise ValueError("evidence must be a regular non-symlink file")
    if path.stat().st_size > 64 * 1024 * 1024:
        raise ValueError("evidence file too large")
    raw = path.read_bytes()
    if len(raw) > 64 * 1024 * 1024:
        raise ValueError("evidence file too large")
    return raw


def parse_evidence_json(raw):
    def unique(pairs):
        out = {}
        for key, value in pairs:
            if key in out:
                raise ValueError("duplicate JSON key")
            out[key] = value
        return out
    return json.loads(raw.decode("utf-8"), object_pairs_hook=unique)


def read_json(path, *, with_sha256=False):
    raw = read_evidence_bytes(path)
    value = parse_evidence_json(raw)
    return (value, hashlib.sha256(raw).hexdigest()) if with_sha256 else value


def fingerprint(path):
    return hashlib.sha256(Path(path).read_bytes()).hexdigest()


def reward(value):
    value = (value or {}).get("rewards", {}).get("reward")
    if value is not None and (type(value) not in (int, float) or not math.isfinite(value) or not 0 <= value <= 1):
        raise ValueError("invalid reward")
    return value


def call_detail(index, record):
    diagnostics = record.get("stream_diagnostics") or {}
    # Failed attempts attach diagnostics to the row. Successful attempts
    # retain them inside the forwarding result.
    result = record.get("result")
    if not diagnostics and isinstance(result, dict) and result.get("call_id") == record["id"]:
        diagnostics = result.get("stream_diagnostics") or {}
    timings = {key: seconds(diagnostics.get(key)) for key in (
        "connected_seconds", "request_attempt_seconds", "request_sent_seconds", "headers_seconds",
        "first_byte_seconds", "terminal_seconds", "closed_seconds", "elapsed_seconds")}
    elapsed = seconds(record.get("elapsed_seconds"))
    if elapsed is None:
        elapsed = timings["elapsed_seconds"]
    error = record.get("error")
    timed_out = error in ("TimeoutError", "socket_timeout", "stream_deadline")
    if error == "upstream_attempt_failed":
        # Prefer the initial failure over a later timeout during cleanup.
        first_error = diagnostics.get("first_error_code")
        connect_timeout = (first_error == "connect_error"
                           and diagnostics.get("first_timeout_reason") == "connect_timeout"
                           and diagnostics.get("first_timeout_source") == "socket_timeout")
        timed_out = first_error in ("socket_timeout", "stream_deadline") or connect_timeout
    # Never copy provider/exception prose into a report. These categories also
    # do not establish whether the provider received or billed a request.
    category = ("timeout" if timed_out else
                "usage_missing" if error in ("usage_missing", "stream_ended_without_complete_usage") else
                "other" if error else None)
    return dict(call_index=index, state=record["state"], elapsed_seconds=elapsed,
                transport_timings=timings, timing_evidence_available=bool(diagnostics),
                error_category=category, authority="diagnostic_only")


def receipt_amount(record, legacy, native):
    values = [amount(record[key]) for key in (legacy, native) if key in record]
    if record.get("call") is not None:
        call = record["call"]
        if not isinstance(call, dict) or call.get("id") != record["id"] or call.get("state") != record["state"]:
            raise ValueError("nested call identity or state mismatch")
        values.append(amount(call.get(native)))
    if not values or any(value != values[0] for value in values):
        raise ValueError("missing or conflicting receipt amount")
    return values[0]


def count_upstream_attempts(records):
    if not isinstance(records, list) or any(not isinstance(row, dict) or
            ("upstream_attempted" in row and type(row["upstream_attempted"]) is not bool) for row in records):
        raise ValueError("invalid upstream attempt evidence")
    if any("upstream_attempted" not in row for row in records):
        return None
    return sum(row["upstream_attempted"] for row in records)


def budget_admission_evidence(native, ledger):
    """Keep native stop receipts and observed gateway denials independent."""
    native = native if isinstance(native, dict) else {}
    cause, denied = native.get("budget_stop_cause"), native.get("denied_calls")
    denials = ledger.get("denials") if ledger is not None else None
    dropped = ledger.get("denials_dropped") if ledger is not None else None
    observed = None
    if denials is not None:
        if not isinstance(denials, list) or any(not isinstance(row, dict) for row in denials):
            raise ValueError("invalid gateway denial evidence")
        observed = {}
        for row in denials:
            reason = row.get("error")
            if (row.get("upstream_opened") is False
                    and reason in ("sample_budget_exhausted", "cohort_budget_exhausted", "sample_call_limit")):
                observed[reason] = observed.get(reason, 0) + 1
    return dict(native_stop_cause=atom(cause) if cause else None,
                native_denied_calls=count(denied) if denied is not None else None,
                observed_gateway_budget_denials=observed,
                gateway_denials_dropped=count(dropped) if dropped is not None else None)


def _captured_thinking(wire, record, protocol):
    pin, identifier = record.get("response_sha256"), record["id"]
    if (not pin or protocol not in ("messages", "responses")
            or not re.fullmatch(r"[A-Za-z0-9_.:-]{1,180}", identifier) or identifier in (".", "..")):
        return None
    try:
        lines, digest = _lines(wire / (identifier + ".response.sse"), with_sha256=True)
        if lines is None or digest != pin:
            return None
        parser = Receipt(protocol)
        receipt, = [usage for event in _events(lines) if (usage := parser.observe(event)) is not None]
    except (OSError, ValueError):
        return None
    if any(receipt[key] != record[key] for key in ("input_tokens", "cached_input_tokens", "output_tokens")):
        return None
    return receipt["thinking_tokens"]


def _usage(summary, ledger, wire):
    fields = ("input_tokens", "cached_input_tokens", "output_tokens")
    total = count(summary["calls"])
    unknown = count(summary["unknown_calls"])
    complete = summary["usage_complete"]
    if type(complete) is not bool or unknown > total or complete != (unknown == 0):
        raise ValueError("inconsistent usage coverage")
    tokens = {k: count(summary[k]) for k in fields}
    if tokens["cached_input_tokens"] > tokens["input_tokens"]:
        raise ValueError("cached tokens exceed input")
    thinking = summary.get("thinking_tokens")
    if thinking is not None and count(thinking) > tokens["output_tokens"]:
        raise ValueError("thinking tokens exceed output")
    result = dict(calls=total, known_calls=total-unknown, unknown_calls=unknown, usage_complete=complete,
        **tokens, call_evidence="summary_only", retained_unknown_cny=None, protocol=None, routes=[],
        thinking=dict(known_tokens=thinking, reported_calls=None, total_calls=total, complete=False),
        known_peak_estimate_cny=str(amount(summary["known_peak_estimate_cny"])),
        known_idle_estimate_cny=(str(amount(summary["known_idle_estimate_cny"]))
                                 if summary.get("known_idle_estimate_cny") is not None else None),
        known_idle_estimate_evidence=("summary_only" if summary.get("known_idle_estimate_cny") is not None else "unavailable"),
        actual_billed_cny=None, sum_request_elapsed_seconds=None, timed_calls=0, tool_seconds=None,
        edit_rejections=None, compaction_events=None, call_details=None)
    if ledger is not None:
        records = ledger["records"]
        if (ledger.get("currency") != "CNY" or not isinstance(records, list) or len(records) != total
                or len({atom(r["id"]) for r in records}) != total):
            raise ValueError("per-call ledger inventory mismatch")
        files = ledger.get("files")
        if isinstance(files, dict):
            file_attempts = count_upstream_attempts(files.get("operations"))
        elif files is not None:
            raise ValueError("invalid upstream attempt evidence")
        else:
            # Current ledgers use null when the Files transport is disabled.
            file_attempts = 0 if "files" in ledger else None
        result["upstream_attempts"] = dict(model=count_upstream_attempts(records), files=file_attempts)
        known = [r for r in records if r["state"] == "known"]
        if len(known) != total-unknown or any(r["state"] not in ("known", "unknown") for r in records):
            raise ValueError("unclosed or conflicting call state")
        for key in fields:
            if sum(count(r[key]) for r in known) != tokens[key]:
                raise ValueError("summary and per-call token counters disagree")
        for r in known:
            if count(r["cached_input_tokens"]) > r["input_tokens"]:
                raise ValueError("cached tokens exceed call input")
            if r.get("thinking_tokens") is not None and count(r["thinking_tokens"]) > r["output_tokens"]:
                raise ValueError("thinking tokens exceed call output")
        cost = sum((receipt_amount(r, "known_peak_estimate_cny", "known_cost") for r in known), Decimal(0))
        if cost != amount(result["known_peak_estimate_cny"]):
            raise ValueError("summary and per-call cost disagree")
        reported = [r["thinking_tokens"] for r in known if r.get("thinking_tokens") is not None]
        all_reported = len(reported) == len(known)
        if thinking is not None and (not all_reported or thinking != sum(reported)):
            raise ValueError("summary and per-call thinking disagree")
        recovered = [_captured_thinking(wire, r, ledger["protocol"]) for r in known
                     if r.get("thinking_tokens") is None]
        recovered = [value for value in recovered if value is not None]
        reported.extend(recovered)
        details = [call_detail(i, r) for i, r in enumerate(records)]
        timed = [detail["elapsed_seconds"] for detail in details if detail["elapsed_seconds"] is not None]
        result.update(call_evidence="per_call_checked", protocol=atom(ledger["protocol"]),
            retained_unknown_cny=str(sum((receipt_amount(r, "reserved_cny", "liability")
                                         for r in records if r["state"] == "unknown"), Decimal(0))),
            thinking=dict(known_tokens=sum(reported) if reported else None, reported_calls=len(reported),
                          total_calls=total, complete=complete and len(reported) == total),
            known_peak_estimate_cny=str(cost), sum_request_elapsed_seconds=sum(timed) if timed else None,
            call_details=details,
            timed_calls=len(timed), routes=(sorted({(atom(r["requested_model"]), atom(r["effort"])) for r in records})
                                           if all(r.get("requested_model") and r.get("effort") for r in records) else []))
        if recovered:
            result["thinking"]["response_readback_calls"] = len(recovered)
        idle_receipts = [amount(r["known_idle_estimate_cny"]) for r in known
                         if r.get("known_idle_estimate_cny") is not None]
        idle = sum(idle_receipts, Decimal(0))
        if len(idle_receipts) == len(known):
            if result["known_idle_estimate_cny"] is not None and idle != amount(result["known_idle_estimate_cny"]):
                raise ValueError("summary and per-call idle estimate disagree")
            result["known_idle_estimate_cny"] = str(idle)
            result["known_idle_estimate_evidence"] = "per_call_checked"
        elif result["known_idle_estimate_cny"] is not None and idle > amount(result["known_idle_estimate_cny"]):
            raise ValueError("partial idle receipts exceed summary estimate")
    result["cache_hit_rate_known_including_first"] = (tokens["cached_input_tokens"] / tokens["input_tokens"]
                                                      if tokens["input_tokens"] else None)
    return result


def native_usage_breakdown(native, usage):
    """Attribute closed native counters after checking their aggregate against wire usage.

    Native and gateway call IDs are independent. This checks aggregate counters,
    not a one-to-one match, and never supplies missing wire thinking counters.
    """
    unavailable = dict(evidence="unavailable", routes=[])
    if (not isinstance(native, dict) or native.get("complete") is not True
            or native.get("call_ledger_complete") is not True
            or usage["call_evidence"] != "per_call_checked" or not usage["usage_complete"]):
        return unavailable
    ledger = native.get("call_ledger")
    if not isinstance(ledger, dict) or not isinstance(ledger.get("records"), list):
        return unavailable
    records = ledger["records"]
    total = usage["calls"]
    if (count(ledger.get("dropped_records")) != 0 or len(records) != total
            or count(native.get("provider_calls")) != total or count(native.get("known_calls")) != total
            or any(count(native.get(key)) != 0 for key in ("unknown_calls", "in_flight", "untracked_calls"))
            or len({atom(r["call_id"]) for r in records}) != total
            or any(r.get("state") != "known" for r in records)):
        raise ValueError("closed native call inventory disagrees with wire usage")
    fields = {"prompt_tokens": "input_tokens", "cached_prompt_tokens": "cached_input_tokens",
              "completion_tokens": "output_tokens"}
    groups = {}
    for record in records:
        tokens = record["tokens"]
        values = {key: count(tokens[key]) for key in fields}
        thinking = tokens.get("reasoning_tokens")
        if (values["cached_prompt_tokens"] > values["prompt_tokens"]
                or thinking is not None and count(thinking) > values["completion_tokens"]):
            raise ValueError("invalid native token counters")
        key = tuple(atom(record.get(k) or "unspecified") for k in ("source", "role", "resolved_model", "effort"))
        group = groups.setdefault(key, dict(calls=0, **{k: 0 for k in fields}, thinking=[]))
        group["calls"] += 1
        for field, value in values.items():
            group[field] += value
        group["thinking"].append(thinking)
    for field, wire_field in fields.items():
        if count(native.get(field)) != usage[wire_field] or sum(g[field] for g in groups.values()) != usage[wire_field]:
            raise ValueError("native and wire token counters disagree")
    thinking_complete = total > 0 and usage["thinking"]["complete"] and all(
        value is not None for group in groups.values() for value in group["thinking"])
    if thinking_complete:
        thinking = sum(sum(group["thinking"]) for group in groups.values())
        if count(native.get("reasoning_tokens")) != thinking or thinking != usage["thinking"]["known_tokens"]:
            raise ValueError("native and wire thinking counters disagree")
    routes = []
    for (source, role, model, effort), group in sorted(groups.items()):
        routes.append(dict(source=source, role=role, model=model, effort=effort, calls=group["calls"],
            **{wire: group[field] for field, wire in fields.items()},
            cache_hit_rate=group["cached_prompt_tokens"] / group["prompt_tokens"] if group["prompt_tokens"] else None,
            thinking_tokens=sum(group["thinking"]) if thinking_complete else None))
    return dict(evidence="native_aggregate_checked", routes=routes)


def native_usage_coverage(native):
    """Project native receipt coverage separately from gateway call accounting."""
    if not isinstance(native, dict) or type(native.get("complete")) is not bool:
        return None
    attempts = native.get("provider_calls")
    attempts = count(attempts) if attempts is not None else None
    unknown, in_flight, untracked = (
        count(value) if value is not None else None
        for value in (native.get("unknown_calls"), native.get("in_flight"), native.get("untracked_calls"))
    )
    if ((attempts is not None and (unknown or 0) + (in_flight or 0) > attempts)
            or (native["complete"] and (unknown or in_flight or untracked))):
        raise ValueError("inconsistent native usage coverage")
    cost = native.get("cost")
    reservation = cost.get("reservation") if isinstance(cost, dict) else None
    retained = reservation.get("retained_amount") if isinstance(reservation, dict) else None
    return dict(complete=native["complete"], attempts=attempts, unknown_calls=unknown,
                in_flight=in_flight, untracked_calls=untracked,
                retained_unknown_cny=str(amount(retained)) if retained is not None else None)


def plan_identifier(record, field, legacy_field):
    identifiers = {atom(record[key]) for key in (field, legacy_field) if key in record}
    if not identifiers:
        raise ValueError(f"missing plan identifier: {field}")
    if len(identifiers) != 1:
        raise ValueError(f"conflicting plan identifiers: {field}")
    return identifiers.pop()


def captured_request_routes(wire, records, protocol):
    """Recover explicit routing from pinned request bodies in legacy ledgers."""
    effort_key = {"responses": "reasoning", "messages": "output_config"}.get(protocol)
    if effort_key is None:
        return []
    routes = set()
    for record in records:
        if record.get("upstream_attempted") is not True or not record.get("body_sha256"):
            return []
        # Tool feedback validates the wire call IDs before this fallback runs.
        path = wire / (record["id"] + ".request.json")
        try:
            body, pin = read_json(path, with_sha256=True)
            if pin != record["body_sha256"] or not isinstance(body, dict):
                return []
            config = body.get(effort_key)
            if not isinstance(config, dict):
                return []
            model, effort = atom(body.get("model")), atom(config.get("effort"))
        except (OSError, ValueError):
            return []
        if record.get("requested_model") not in (None, model) or record.get("effort") not in (None, effort):
            return []
        routes.add((model, effort))
    return sorted(routes)


def load_run(root):
    root = Path(root).resolve()
    report_path = root / "report.json"
    control, control_sha = read_json(report_path, with_sha256=True) if report_path.is_file() else (None, None)
    synthetic = False
    zero_mode = False
    if control is not None:
        if not isinstance(control, dict):
            raise ValueError("invalid report adapter")
        if "all_usage_synthetic" in control and type(control["all_usage_synthetic"]) is not bool:
            raise ValueError("invalid synthetic evidence marker")
        synthetic = control.get("all_usage_synthetic") is True
        if synthetic and "real_provider_calls" in control and count(control["real_provider_calls"]) != 0:
            raise ValueError("synthetic evidence contains real provider calls")
    closeout = root / "dispatch-closeout.json"
    has_closeout = closeout.exists() or closeout.is_symlink()
    # Legacy runs may have only a scoreboard. Cohort launchers publish a
    # progress scoreboard before committing the canonical dispatch closeout.
    receipt = closeout if has_closeout else root / "scoreboard.json"
    nested_ledger_layout = receipt.exists() or receipt.is_symlink()
    if nested_ledger_layout:
        data, source_sha = read_json(receipt, with_sha256=True)
        status = data.get("status")
        if (status in ("not_started", "running")
                or (has_closeout and (not isinstance(status, str) or not status.strip()))):
            raise ValueError("execution record is not terminal")
        if not has_closeout and ("finalization_checks_passed" in data
                                 or {"factory_calls", "validated_zero_requests"} <= data.keys()):
            raise ValueError("canonical dispatch closeout is missing")
        if has_closeout and "finalization_checks_passed" in data and data["finalization_checks_passed"] is not True:
            raise ValueError("canonical dispatch closeout finalization is unverified")
        entries = data["samples"]
        zero_mode = data.get("zero_mode", False)
        if type(zero_mode) is not bool:
            raise ValueError("invalid zero-mode evidence marker")
        kind = "synthetic_preflight" if synthetic else "recorded_run"
        if zero_mode:
            if count(data.get("real_provider_calls")) != 0:
                raise ValueError("zero-mode evidence contains real provider calls")
            kind = "zero_mode_preflight"
        if synthetic:
            # Actual-entry controls publish the same scoreboard and nested wire
            # layout as paid runs. Storage layout cannot establish provenance.
            if (len(entries) != 1
                    or atom(control.get("case", "")).split("-", 1)[0] != entries[0]["sample"]["agent"]
                    or json.dumps(control.get("totals"), sort_keys=True, allow_nan=False)
                    != json.dumps(entries[0]["summary"], sort_keys=True, allow_nan=False)):
                raise ValueError("synthetic marker and scoreboard disagree")
    elif control is not None:
        data, source_sha = control, control_sha
        if not synthetic:
            raise ValueError("unsupported report adapter")
        ledger = read_json(root / "wire/ledger.json")
        agent = data["case"].split("-", 1)[0]
        entries = [dict(sample=dict(agent=agent, sample_id=ledger["sample"], task="synthetic-control",
                                   task_ref="synthetic-control"), summary=data["totals"],
                        deadline=data["operator_deadline"], official_reward=data.get("result", {}).get("verifier_result"),
                        normal_completion=data.get("native", {}).get("finish_reason") == "completed")]
        kind = "synthetic_preflight"
    else:
        # Missing scores do not prove dispatch never started. A partially
        # written run must not be reported as an unstarted plan.
        markers = ("dispatch-claim.json", "dispatch-progress.json", "cohort", "wire", "trials")
        if any((root / name).exists() or (root / name).is_symlink() for name in markers):
            raise ValueError("execution evidence exists without a scoreboard")
        plan, source_sha = read_json(root / "plan.json", with_sha256=True)
        task, task_ref = plan_identifier(plan, "task", "target_task"), atom(plan["task_ref"])
        return [dict(agent=atom(arm["agent"]), sample_id=plan_identifier(arm, "sample_id", "new_sample_id"),
                     task=task, task_ref=task_ref, status="not_started", reward=None, calls=None,
                     evidence_kind="unstarted", source_sha256=source_sha) for arm in plan["arms"]]
    classification_sha = source_sha if zero_mode else control_sha
    rows = []
    for entry in entries:
        sample = entry["sample"]
        identifier = atom(sample["sample_id"])
        if "/" in identifier or identifier in (".", ".."):
            raise ValueError("unsafe sample identifier")
        path = root / "wire" / identifier / "ledger.json" if nested_ledger_layout else root / "wire/ledger.json"
        if path.is_file() and (not path.resolve().is_relative_to(root) or path.resolve() != path):
            raise ValueError("ledger must not use symbolic links")
        ledger = read_json(path) if path.is_file() else None
        if ledger is not None and ledger["sample"] != identifier:
            raise ValueError("ledger sample mismatch")
        usage = _usage(entry["summary"], ledger, path.parent)
        native = (entry.get("native") or {}).get("native_usage")
        usage["budget_admission"] = budget_admission_evidence(native, ledger)
        usage["usage_breakdown"] = native_usage_breakdown(native, usage)
        coverage = native_usage_coverage(native)
        usage["native_usage_coverage"] = coverage
        usage["wire_usage_complete"] = usage["usage_complete"]
        if coverage is not None and not coverage["complete"]:
            usage["usage_complete"] = False
        route_evidence = "ledger_metadata" if usage["routes"] else "unavailable"
        if ledger is not None:
            dsh = sample["agent"] == "dsh"
            feedback = collect_tool_feedback(path.parent, ledger["records"], ledger["protocol"],
                root / "trials" / identifier / "agent" / ("notifications.jsonl" if dsh else "yhc.jsonl"),
                native_format="dsh_sdk" if dsh else "yhc_events", native_session_id=identifier if dsh else None)
            usage.update(tool_feedback=feedback, edit_rejections=feedback["edit_rejections"])
            if not usage["routes"]:
                usage["routes"] = captured_request_routes(path.parent, ledger["records"], ledger["protocol"])
                if usage["routes"]:
                    route_evidence = "digest_bound_requests"
        deadline = entry.get("deadline") or {}
        outcome = entry.get("outcome") or {}
        rows.append(dict(agent=atom(sample["agent"]), sample_id=identifier, task=atom(sample["task"]),
            task_ref=atom(sample["task_ref"]), evidence_kind=kind, source_sha256=source_sha,
            route_evidence=route_evidence,
            dispatch_closeout_sha256=source_sha if has_closeout and kind == "recorded_run" else None,
            classification_source_sha256=classification_sha if zero_mode or synthetic else None,
            ledger_sha256=fingerprint(path) if ledger is not None else None,
            status="completed" if entry.get("normal_completion") is True else "interrupted_or_unverified",
            reward=reward(entry.get("official_reward")), agent_seconds=seconds(deadline.get("agent_elapsed_seconds")),
            operator_status=atom(outcome["ledger_status"]) if outcome.get("ledger_status") else None,
            outcome_reason=atom(outcome["reason"]) if outcome.get("reason") else None,
            terminal_reason=atom(deadline["reason"]) if deadline.get("reason") else None, **usage))
    return rows


def validate_synthetic_reference_step(step, token_fields):
    """Recognize Claude Code's generated assistant message with zero usage."""
    metrics = step.get("metrics")
    if (step.get("llm_call_count") != 1 or not isinstance(metrics, dict)
            or any(count(metrics.get(field)) for field in token_fields)):
        raise ValueError("synthetic reference step has unverified usage")
    extra = metrics.get("extra")
    if extra is None:
        return
    if not isinstance(extra, dict):
        raise ValueError("invalid synthetic reference metrics extra")
    for name in ("cache_creation_input_tokens", "cache_read_input_tokens"):
        if extra.get(name) is not None and count(extra[name]):
            raise ValueError("synthetic reference step has usage")
    for name in ("output_tokens_details", "server_tool_use", "cache_creation"):
        details = extra.get(name)
        if details is None:
            continue
        if not isinstance(details, dict) or any(count(value) for value in details.values() if value is not None):
            raise ValueError("synthetic reference step has unverified usage")


def load_reference_trajectory(path):
    """ATIF v1.7 counters only; messages, reasoning and tool payloads never leave this reader."""
    data, source_sha = read_json(path, with_sha256=True)
    if (not isinstance(data, dict) or data.get("schema_version") != "ATIF-v1.7"
            or not isinstance(data.get("steps"), list) or not isinstance(data.get("agent"), dict)):
        raise ValueError("unsupported reference trajectory")
    steps, identifiers = [], set()
    fields = {"input_tokens": "prompt_tokens", "cached_input_tokens": "cached_tokens", "output_tokens": "completion_tokens"}
    synthetic_steps = 0
    for step in data["steps"]:
        if not isinstance(step, dict):
            raise ValueError("invalid reference step")
        identifier = count(step["step_id"])
        copied = step.get("is_copied_context")
        calls = step.get("llm_call_count")
        if (identifier == 0 or identifier in identifiers or step.get("source") not in ("agent", "user", "system")
                or copied is not None and type(copied) is not bool):
            raise ValueError("invalid reference step")
        identifiers.add(identifier)
        if calls is not None:
            count(calls)
        if step["source"] != "agent":
            if step.get("metrics") is not None:
                raise ValueError("non-agent reference metrics")
        elif calls == 0:
            if step.get("metrics") is not None:
                raise ValueError("deterministic reference step has usage")
        elif not copied:
            if data["agent"].get("name") == "claude-code" and step.get("model_name") == "<synthetic>":
                validate_synthetic_reference_step(step, fields.values())
                synthetic_steps += 1
            else:
                steps.append(step)
    if not steps:
        raise ValueError("reference contains no model steps")
    values = {key: [] for key in fields}
    thinking, cache_rows = [], []
    out_of_range_thinking_steps = 0
    for step in steps:
        metrics = step.get("metrics")
        if metrics is None:
            continue
        if not isinstance(metrics, dict):
            raise ValueError("invalid reference metrics")
        for key, field in fields.items():
            if metrics.get(field) is not None:
                values[key].append(count(metrics[field]))
        prompt, cached = metrics.get("prompt_tokens"), metrics.get("cached_tokens")
        if prompt is not None and cached is not None:
            if cached > prompt:
                raise ValueError("reference cached tokens exceed input")
            cache_rows.append((prompt, cached))
        extra = metrics.get("extra")
        if extra is not None and not isinstance(extra, dict):
            raise ValueError("invalid reference metrics extra")
        details = (extra or {}).get("output_tokens_details")
        if details is not None and not isinstance(details, dict):
            raise ValueError("invalid reference output details")
        aliases = [count(details[key]) for key in ("thinking_tokens", "reasoning_tokens")
                   if details is not None and details.get(key) is not None]
        if aliases:
            if len(set(aliases)) != 1:
                raise ValueError("conflicting reference thinking aliases")
            if metrics.get("completion_tokens") is not None and aliases[0] > metrics["completion_tokens"]:
                out_of_range_thinking_steps += 1
            else:
                thinking.append(aliases[0])
    final = data.get("final_metrics")
    if final is not None and not isinstance(final, dict):
        raise ValueError("invalid reference final metrics")
    final = final or {}
    totals = {key: sum(rows) if rows else None for key, rows in values.items()}
    for key, field in fields.items():
        aggregate = final.get("total_" + field)
        if aggregate is not None:
            count(aggregate)
            if len(values[key]) == len(steps) and aggregate != totals[key]:
                raise ValueError("reference step and final metric scopes disagree")
    reported_calls = [step.get("llm_call_count") for step in steps]
    models = sorted({atom(step.get("model_name") or data["agent"].get("model_name")) for step in steps})
    thinking_coverage = dict(known_tokens=sum(thinking) if thinking else None, reported_steps=len(thinking),
                             total_steps=len(steps), complete=len(thinking) == len(steps))
    if out_of_range_thinking_steps:
        thinking_coverage["out_of_range_steps"] = out_of_range_thinking_steps
    synthetic_coverage = {"synthetic_agent_steps": synthetic_steps} if synthetic_steps else {}
    return dict(source_sha256=source_sha, evidence_kind="reference_trajectory", reward=None, actual_billed_cny=None,
        agent=atom(data["agent"].get("name")), model=models[0] if len(models) == 1 else "mixed", models=models,
        model_calls=sum(reported_calls) if all(c is not None for c in reported_calls) else None,
        **totals, reported_metric_steps={key: len(rows) for key, rows in values.items()},
        usage_complete=all(len(rows) == len(steps) for rows in values.values()),
        cache_hit_rate_known_including_first=sum(c for _, c in cache_rows) / sum(p for p, _ in cache_rows)
            if sum(p for p, _ in cache_rows) else None,
        cache_reported_steps=len(cache_rows), thinking=thinking_coverage, **synthetic_coverage)


def build_report(roots, reference_trajectories=()):
    rows = [row for root in roots for row in load_run(root)]
    if len({r["sample_id"] for r in rows}) != len(rows):
        raise ValueError("duplicate sample would double count")
    pairs = {}
    for row in rows:
        if row["evidence_kind"] != "recorded_run" or not row.get("routes"):
            continue
        key = (row["task_ref"], tuple(tuple(r) for r in row["routes"]))
        pairs.setdefault(key, []).append(row)
    references = [load_reference_trajectory(path) for path in reference_trajectories]
    if len({r["source_sha256"] for r in references}) != len(references):
        raise ValueError("duplicate reference would double count")
    paired = []
    for (task_ref, _), group in pairs.items():
        if {r["agent"] for r in group} >= {"dsh", "yhc"}:
            closeouts = {r["dispatch_closeout_sha256"] for r in group}
            paired.append(dict(task_ref=task_ref, samples=[r["sample_id"] for r in group],
                               same_dispatch_closeout=None if None in closeouts else len(closeouts) == 1))
    return dict(schema_version=1, authority="diagnostic_only", samples=rows, reference_trajectories=references,
                paired_tasks=paired,
                stability_established=False,
                limitations=["known_usage_cache_ratio_is_not_full_coverage_when_unknown_calls_exist",
                             "native_and_gateway_reservations_may_overlap",
                             "request_duration_sum_is_not_wall_time_or_tool_time",
                             "thinking_characters_are_not_token_counters",
                             "reference_trajectories_do_not_establish_reward_billing_or_a_matched_pair",
                             "paired_aliases_do_not_pin_provider_weights_or_isolate_protocol_effects",
                             "operator_artifacts_are_not_provider_bills_or_resume_authority"])


def markdown(report):
    lines = ["# Offline harness comparison", "", "Diagnostic only; no stability or billing authority.", "",
             "| Agent | Sample | Evidence | Reward | Gateway known/total calls | Known CNY (idle / peak) | Gateway unknown reserve CNY | Cache, known calls | Known thinking tokens |",
             "|---|---|---|---:|---:|---:|---:|---:|---:|"]
    for r in report["samples"]:
        value = lambda key: "unavailable" if r.get(key) is None else str(r[key])
        cache = r.get("cache_hit_rate_known_including_first")
        thinking = r.get("thinking", {}).get("known_tokens")
        lines.append(f"| {r['agent']} | {r['sample_id']} | {r['evidence_kind']} | {value('reward')} | "
                     f"{value('known_calls')}/{value('calls')} | {value('known_idle_estimate_cny')} / {value('known_peak_estimate_cny')} | "
                     f"{value('retained_unknown_cny')} | "
                     f"{format(cache, '.2%') if cache is not None else 'unavailable'} | "
                     f"{thinking if thinking is not None else 'unavailable'} |")
    lines += ["", "Idle estimates retain their own evidence coverage; they are not provider bills.", "",
              "| Agent | Sample | Completion | Operator status / reason | Idle estimate evidence | Requested route evidence |",
              "|---|---|---|---|---|---|"]
    for r in report["samples"]:
        lines.append(f"| {r['agent']} | {r['sample_id']} | {r['status']} | "
                     f"{r.get('operator_status') or 'unavailable'} / {r.get('outcome_reason') or r.get('terminal_reason') or 'unavailable'} | "
                     f"{r.get('known_idle_estimate_evidence', 'unavailable')} | {r.get('route_evidence', 'unavailable')} |")
    if report.get("paired_tasks"):
        lines += ["", "Groups share a task reference and requested routes. Dispatch scope does not establish equal budgets.",
                  "", "| Task reference | Samples | Dispatch scope |", "|---|---|---|"]
        scopes = {True: "Same canonical closeout", False: "Multiple canonical closeouts", None: "Unavailable"}
        for group in report["paired_tasks"]:
            lines.append(f"| {group['task_ref']} | {', '.join(group['samples'])} | "
                         f"{scopes[group.get('same_dispatch_closeout')]} |")
    budget_rows = [(row, evidence) for row in report["samples"] if (evidence := row.get("budget_admission"))
                   and (row.get("operator_status") == "budget_paused" or evidence["native_stop_cause"]
                        or evidence["observed_gateway_budget_denials"])]
    if budget_rows:
        lines += ["", "Native and gateway denials are reported separately. Omitted gateway receipts may include any denial reason.", "",
                  "| Agent | Sample | Native budget stop cause | Native denied calls | Observed gateway budget denials before upstream | Omitted gateway denial receipts |",
                  "|---|---|---|---:|---|---:|"]
        for row, evidence in budget_rows:
            observed = evidence["observed_gateway_budget_denials"]
            breakdown = ("unavailable" if observed is None else
                         ", ".join(f"{reason}={total}" for reason, total in sorted(observed.items())) or "0")
            cause, denied, dropped = ("unavailable" if evidence[key] is None else str(evidence[key])
                for key in ("native_stop_cause", "native_denied_calls", "gateway_denials_dropped"))
            lines.append(f"| {row['agent']} | {row['sample_id']} | {cause} | {denied} | {breakdown} | {dropped} |")
    attempts = [(row, row["upstream_attempts"]) for row in report["samples"]
                if any(value is not None for value in row.get("upstream_attempts", {}).values())]
    if attempts:
        lines += ["", "Upstream attempts describe gateway transport activity. Billing and response success have separate evidence.", "",
                  "| Agent | Sample | Model upstream attempts | Files upstream attempts |",
                  "|---|---|---:|---:|"]
        for row, counters in attempts:
            model, files = ["unavailable" if counters[key] is None else str(counters[key]) for key in ("model", "files")]
            lines.append(f"| {row['agent']} | {row['sample_id']} | {model} | {files} |")
    native_samples = [(r, r["native_usage_coverage"]) for r in report["samples"]
                      if r.get("native_usage_coverage") is not None]
    if native_samples:
        lines += ["", "Native attempts and retained amounts have their own coverage. The two ledgers may overlap.", "",
                  "| Agent | Sample | Native attempts | Native unknown attempts | Native retained CNY | Native usage |",
                  "|---|---|---:|---:|---:|---|"]
        for r, coverage in native_samples:
            values = ["unavailable" if coverage[key] is None else str(coverage[key])
                      for key in ("attempts", "unknown_calls", "retained_unknown_cny")]
            lines.append(f"| {r['agent']} | {r['sample_id']} | {' | '.join(values)} | "
                         f"{'complete' if coverage['complete'] else 'incomplete'} |")
    routes = [(r, route) for r in report["samples"] for route in (r.get("usage_breakdown") or {}).get("routes", [])]
    if routes:
        lines += ["", "Closed native route counters match aggregate wire usage; individual call IDs are not correlated.", "",
                  "| Agent / sample | Source / role | Model / effort | Calls | Input / cached / output | Cache | Thinking |",
                  "|---|---|---|---:|---:|---:|---:|"]
        for r, route in routes:
            cache = route["cache_hit_rate"]
            thinking = route["thinking_tokens"]
            lines.append(f"| {r['agent']} / {r['sample_id']} | {route['source']} / {route['role']} | "
                         f"{route['model']} / {route['effort']} | {route['calls']} | "
                         f"{route['input_tokens']} / {route['cached_input_tokens']} / {route['output_tokens']} | "
                         f"{format(cache, '.2%') if cache is not None else 'unavailable'} | "
                         f"{thinking if thinking is not None else 'unavailable'} |")
    lines += ["", "Text returns are observations from later digest-verified requests. Tool execution and side effects have separate evidence.",
              "Observed read guard counts require matching YHC failure and later wire text. They can undercount when evidence is incomplete.", "",
              "| Agent | Wire inventory | Emitted tool requests | Native unmatched | Unmatched with text return | Verified request captures | Edit completed/failed/emitted | Observed read guard rejections | Edit rejections |",
              "|---|---|---|---:|---:|---:|---:|---|---:|"]
    for r in report["samples"]:
        feedback = r.get("tool_feedback") or {}
        counts = feedback.get("emitted_counts")
        counts = ", ".join(f"{name}={count}" for name, count in sorted(counts.items())) if counts else (
            "0" if counts == {} else "unavailable")
        edit = feedback.get("edit") or {}
        guards = feedback.get("observed_read_guard_rejections") or {}
        guard_counts = ", ".join(f"{kind}={count}" for kind, count in sorted(guards.items())) or "unavailable"
        returns = feedback.get("wire_text_feedback") or {}
        value = lambda v: "unavailable" if v is None else str(v)
        capture_coverage = f"{returns['verified_requests']}/{feedback['expected_responses']}" if returns else "unavailable"
        lines.append(f"| {r['agent']} | {feedback.get('wire_inventory', 'unavailable')} | {counts} | "
                     f"{value(feedback.get('unmatched_emitted_calls'))} | "
                     f"{value(returns.get('native_unmatched_with_return'))} | "
                     f"{capture_coverage} | "
                     f"{value(edit.get('completed'))}/{value(edit.get('failed'))}/{value(edit.get('emitted'))} "
                     f"({edit.get('coverage', 'unavailable')}) | {guard_counts} | {value(r.get('edit_rejections'))} |")
    bash_rows = [(row, (row.get("tool_feedback") or {}).get("bash_exit_markers", {}))
                 for row in report["samples"]]
    if any(markers.get("text_returns") is not None for _, markers in bash_rows):
        lines += ["", "Exit markers are text observations from later verified requests. "
                  "Shell stdout can contain the same marker. Missing markers give no process exit evidence.", "",
                  "| Agent | Sample | Bash text returns | Nonzero exit marker | Also native completed |",
                  "|---|---|---:|---:|---:|"]
        for row, markers in bash_rows:
            counts = ["unavailable" if markers.get(key) is None else str(markers[key])
                      for key in ("text_returns", "nonzero", "native_completed_nonzero")]
            lines.append(f"| {row['agent']} | {row['sample_id']} | {' | '.join(counts)} |")
    if report.get("reference_trajectories"):
        lines += ["", "Reference counters only; scoring, billing and matched-pair evidence are separate.", "",
                  "| Reference agent | Model | Reported calls | Cache, reported steps | Known thinking tokens | Thinking steps |",
                  "|---|---|---:|---:|---:|---:|"]
        for r in report["reference_trajectories"]:
            cache, thinking = r["cache_hit_rate_known_including_first"], r["thinking"]
            coverage = f"{thinking['reported_steps']}/{thinking['total_steps']}"
            if out_of_range := thinking.get("out_of_range_steps"):
                coverage += f" ({out_of_range} out of range)"
            lines.append(f"| {r['agent']} | {r['model']} | {r['model_calls'] if r['model_calls'] is not None else 'unavailable'} | "
                         f"{format(cache, '.2%') if cache is not None else 'unavailable'} | "
                         f"{thinking['known_tokens'] if thinking['known_tokens'] is not None else 'unavailable'} | "
                         f"{coverage} |")
        synthetic = sum(r.get("synthetic_agent_steps", 0) for r in report["reference_trajectories"])
        if synthetic:
            lines += ["", f"Counted {synthetic} Claude Code synthetic agent step(s) separately from reported model usage."]
    return "\n".join(lines) + "\n"


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--run", type=Path, action="append", required=True)
    parser.add_argument("--output", type=Path, required=True)
    parser.add_argument("--markdown", type=Path)
    parser.add_argument("--reference-trajectory", type=Path, action="append", default=[], help="Read-only ATIF v1.7 usage")
    args = parser.parse_args()
    report = build_report(args.run, args.reference_trajectory)
    # Reject both destination collisions before publishing either report.
    if args.output.exists() or args.markdown is not None and (args.markdown.exists() or args.markdown == args.output):
        raise FileExistsError("report destination already exists")
    with args.output.open("x", encoding="utf-8") as stream:
        json.dump(report, stream, indent=2, allow_nan=False)
        stream.write("\n")
    if args.markdown is not None:
        with args.markdown.open("x", encoding="utf-8") as stream:
            stream.write(markdown(report))


if __name__ == "__main__":
    main()
