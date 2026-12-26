import { useEffect, useState, type FormEvent } from "react";
import { createRoot } from "react-dom/client";
import "./style.css";

type Run = {
    pause_requested: boolean;
    cancel_requested: boolean;
    run_id: string;
    agent_id: string;
    name: string;
    kind: string;
    state: string;
    priority: number;
    step: number;
    version: number;
    tokens: number | null;
    cost_units: number | null;
    tool_permissions: string[];
    approval_pending: boolean;
    failure_code?: string;
};
type Snapshot = {
    system: { heap_bytes: number; goroutines: number };
    runs: Run[];
    stats: {
        workers: number;
        queued: number;
        active: number;
        closing: boolean;
    };
    policy: string;
    sampled_at: string;
    telemetry: {
        tokens: number;
        cost_units: number;
        unknown_usage: number;
        evicted_spans: number;
        operations: Record<string, number>;
    };
};
type Span = {
    sequence: number;
    trace_id: string;
    span_id: string;
    parent_id: string;
    operation: string;
    outcome: string;
    duration_seconds: number;
    started: string;
};
type History = {
    events: {
        sequence: number;
        action: string;
        from: string;
        to: string;
        step: number;
        at: string;
    }[];
    truncated: boolean;
    next_after: number;
};
type Observation = Record<string, string | number | boolean>;
type Benchmarks = {
    source: string;
    dataset: string;
    recorded: string;
    observations: Observation[];
};
type Tab = "Agents" | "Approvals" | "Benchmarks" | "Runtime";
const terminal = (state: string) =>
    ["Completed", "Failed", "Cancelled"].includes(state);
const number = (value: number | null | undefined) =>
    value == null ? "—" : value.toLocaleString();

async function request<T>(
    token: string,
    path: string,
    body?: unknown,
    signal?: AbortSignal,
): Promise<T> {
    const response = await fetch(path, {
        method: body === undefined ? "GET" : "POST",
        headers: {
            Authorization: `Bearer ${token}`,
            ...(body === undefined
                ? {}
                : { "Content-Type": "application/json" }),
        },
        ...(body === undefined ? {} : { body: JSON.stringify(body) }),
        signal,
    });
    if (!response.ok) {
        const data = await response
            .json()
            .catch(() => ({ error: "Request failed" }));
        throw new Error(
            response.status === 401
                ? "Credential rejected. Connect again with an operator token."
                : data.error || "Request failed",
        );
    }
    return response.json();
}

function App() {
    const [token, setToken] = useState("");
    const [credential, setCredential] = useState("");
    const [data, setData] = useState<Snapshot | null>(null);
    const [tab, setTab] = useState<Tab>("Agents");
    const [selected, setSelected] = useState("");
    const [filter, setFilter] = useState("All");
    const [query, setQuery] = useState("");
    const [error, setError] = useState("");
    const [busy, setBusy] = useState(false);
    const [name, setName] = useState("");
    const [kind, setKind] = useState("mock");
    const [history, setHistory] = useState<History | null>(null);
    const [spans, setSpans] = useState<Span[]>([]);
    const [detailError, setDetailError] = useState("");
    const [bench, setBench] = useState<Benchmarks | null>(null);
    const [benchError, setBenchError] = useState("");
    const [samples, setSamples] = useState<
        { active: number; queued: number }[]
    >([]);
    const run = data?.runs.find((r) => r.run_id === selected);
    useEffect(() => {
        setSpans([]);
    }, [selected, token]);
    const refresh = async (t: string) => {
        const value = await request<Snapshot>(t, "/api/state");
        setData(value);
        return value;
    };
    useEffect(() => {
        if (!token) return;
        let stopped = false;
        let timer: ReturnType<typeof setTimeout>;
        const controller = new AbortController();
        const poll = async () => {
            try {
                const next = await request<Snapshot>(
                    token,
                    "/api/state",
                    undefined,
                    controller.signal,
                );
                if (!stopped) {
                    setData(next);
                    setSamples((old) => [
                        ...old.slice(-29),
                        {
                            active: next.stats.active,
                            queued: next.stats.queued,
                        },
                    ]);
                }
            } catch (e) {
                if (!stopped) setError((e as Error).message);
            } finally {
                if (!stopped) timer = setTimeout(poll, 1000);
            }
        };
        void poll();
        return () => {
            stopped = true;
            clearTimeout(timer);
            controller.abort();
        };
    }, [token]);
    useEffect(() => {
        setHistory(null);
        setDetailError("");
        if (!token || !selected) return;
        const c = new AbortController();
        request<History>(
            token,
            `/api/runs/${selected}/history`,
            undefined,
            c.signal,
        )
            .then(setHistory)
            .catch((e) => {
                if (!c.signal.aborted) setDetailError(e.message);
            });
        return () => c.abort();
    }, [token, selected, run?.version]);
    useEffect(() => {
        if (!token || !selected) {
            setSpans([]);
            return;
        }
        const c = new AbortController();
        request<{ spans: Span[] }>(
            token,
            `/api/runs/${selected}/traces`,
            undefined,
            c.signal,
        )
            .then((value) => setSpans(value.spans))
            .catch((e) => {
                if (!c.signal.aborted) setDetailError(e.message);
            });
        return () => c.abort();
    }, [token, selected, data?.sampled_at]);
    useEffect(() => {
        if (tab !== "Benchmarks" || !token || bench) return;
        const c = new AbortController();
        request<Benchmarks>(token, "/api/benchmarks", undefined, c.signal)
            .then(setBench)
            .catch((e) => {
                if (!c.signal.aborted) setBenchError(e.message);
            });
        return () => c.abort();
    }, [tab, token, bench]);
    async function connect(e: FormEvent) {
        e.preventDefault();
        setBusy(true);
        setError("");
        try {
            await refresh(credential);
            setToken(credential);
            setCredential("");
        } catch (e) {
            setError((e as Error).message);
        } finally {
            setBusy(false);
        }
    }
    async function mutate(path: string, body: unknown) {
        setBusy(true);
        setError("");
        try {
            const result = await request<Run>(token, path, body);
            await refresh(token);
            return result;
        } catch (e) {
            setError((e as Error).message);
        } finally {
            setBusy(false);
        }
    }
    async function submit(e: FormEvent) {
        e.preventDefault();
        const result = await mutate("/api/runs", { name, kind, priority: 5 });
        if (result) {
            setSelected(result.run_id);
            setName("");
            setFilter("All");
            setTab("Agents");
        }
    }
    const control = (action: string, priority?: number) =>
        mutate(`/api/runs/${selected}/control`, {
            action,
            ...(priority === undefined ? {} : { priority }),
        });
    const disconnect = () => {
        setToken("");
        setCredential("");
        setData(null);
        setSelected("");
        setHistory(null);
        setSpans([]);
        setBench(null);
        setSamples([]);
        setError("");
    };

    if (!token)
        return (
            <main className="login">
                <div className="login-brand">
                    <span className="brand-symbol">A</span> AIOS{" "}
                    <span>CONTROL ROOM</span>
                </div>
                <section className="login-card">
                    <p className="eyebrow">LOCAL OPERATOR ACCESS</p>
                    <h1>
                        Your agents.
                        <br />
                        One control room.
                    </h1>
                    <p>
                        Inspect execution, manage work and see how the runtime
                        is behaving.
                    </p>
                    <form onSubmit={connect}>
                        <label htmlFor="credential">Operator token</label>
                        <input
                            id="credential"
                            type="password"
                            autoComplete="off"
                            value={credential}
                            onChange={(e) => setCredential(e.target.value)}
                            required
                            minLength={32}
                        />
                        <button className="primary" disabled={busy}>
                            {busy ? "Connecting…" : "Connect to runtime →"}
                        </button>
                    </form>
                    {error && (
                        <p role="alert" className="error">
                            {error}
                        </p>
                    )}
                    <p className="hint">
                        Your token stays in this tab’s memory. Reloading
                        disconnects the console.
                    </p>
                </section>
                <p className="login-foot">
                    GO RUNTIME <span>·</span> COOPERATIVE EXECUTION{" "}
                    <span>·</span> LOCAL CONTROL
                </p>
            </main>
        );

    const pending = data?.runs.filter((r) => r.approval_pending) || [];
    const visible = (data?.runs || []).filter(
        (r) =>
            (filter === "All" || r.state === filter) &&
            `${r.name} ${r.run_id}`.toLowerCase().includes(query.toLowerCase()),
    );
    return (
        <div className="shell">
            <aside className="sidebar">
                <a
                    className="brand"
                    href="#"
                    onClick={(e) => {
                        e.preventDefault();
                        setTab("Agents");
                    }}
                >
                    <span className="brand-symbol">A</span>
                    <span>
                        AIOS<small>CONTROL ROOM</small>
                    </span>
                </a>
                <div className="workspace">
                    <span className="status-dot" />
                    <div>
                        Local runtime<small>{location.host}</small>
                    </div>
                </div>
                <p className="nav-label">WORKSPACE</p>
                <nav>
                    {(
                        [
                            "Agents",
                            "Approvals",
                            "Benchmarks",
                            "Runtime",
                        ] as Tab[]
                    ).map((item, i) => (
                        <button
                            key={item}
                            className={tab === item ? "nav active" : "nav"}
                            onClick={() => setTab(item)}
                        >
                            <span className="nav-icon" aria-hidden="true">
                                {["▦", "◇", "▥", "⌘"][i]}
                            </span>
                            {item}
                            {item === "Approvals" && pending.length > 0 && (
                                <b>{pending.length}</b>
                            )}
                        </button>
                    ))}
                </nav>
                <div className="sidebar-bottom">
                    <span className="mini-tag">IN-MEMORY</span>
                    <p>
                        Operator console
                        <br />
                        <small>Server-owned programs only</small>
                    </p>
                    <button
                        className="logout"
                        disabled={busy}
                        onClick={disconnect}
                    >
                        Disconnect ↗
                    </button>
                </div>
            </aside>
            <div className="content">
                <header className="topbar">
                    <span>
                        Workspace <span className="slash">/</span>{" "}
                        <strong>{tab}</strong>
                    </span>
                    <div className="connection">
                        <span className="status-dot" />
                        {data?.stats.closing ? "Shutting down" : "Connected"}
                        <button
                            className="disconnect"
                            disabled={busy}
                            onClick={disconnect}
                        >
                            Disconnect
                        </button>
                    </div>
                </header>
                <main className="main">
                    <div className="page-heading">
                        <div>
                            <p className="eyebrow">RUNTIME OVERVIEW</p>
                            <h1>
                                {tab === "Agents"
                                    ? "Agent processes"
                                    : tab === "Approvals"
                                      ? "Approval inbox"
                                      : tab === "Benchmarks"
                                        ? "Evaluation lab"
                                        : "Runtime health"}
                            </h1>
                            <p>
                                {tab === "Agents"
                                    ? "Follow the work, from ready queue to completion."
                                    : tab === "Approvals"
                                      ? "Review the exact operation before allowing it to run."
                                      : tab === "Benchmarks"
                                        ? "Reproducible observations from the saved synthetic evaluation."
                                        : "A live view of this process and its execution capacity."}
                            </p>
                        </div>
                        <span className="sample-time">
                            {data
                                ? `Sampled ${new Date(data.sampled_at).toLocaleTimeString()}`
                                : "Waiting for runtime…"}
                        </span>
                    </div>
                    {error && (
                        <div role="alert" className="error banner">
                            {error}
                            <button
                                onClick={() => setError("")}
                                aria-label="Dismiss error"
                            >
                                ×
                            </button>
                        </div>
                    )}
                    {data && (
                        <>
                            <section className="cards">
                                <Metric
                                    label="ACTIVE WORKERS"
                                    value={`${data.stats.active} / ${data.stats.workers}`}
                                    note="Occupied execution slots"
                                />
                                <Metric
                                    label="READY QUEUE"
                                    value={number(data.stats.queued)}
                                    note="Waiting for a worker"
                                />
                                <Metric
                                    label="COMPLETED"
                                    value={number(
                                        data.runs.filter(
                                            (r) => r.state === "Completed",
                                        ).length,
                                    )}
                                    note={`${data.runs.filter((r) => r.state === "Failed").length} failed · ${data.runs.length} retained runs`}
                                />
                                <Metric
                                    label="TOKEN USAGE"
                                    value={number(data.telemetry.tokens)}
                                    note="Known usage · synthetic provider"
                                />
                            </section>
                            {tab === "Agents" && (
                                <>
                                    <section className="panel create">
                                        <div>
                                            <h2>New agent</h2>
                                            <p>
                                                Choose a host-owned program.
                                                Start it when you’re ready.
                                            </p>
                                        </div>
                                        <form onSubmit={submit}>
                                            <input
                                                aria-label="Agent name"
                                                placeholder="Give your agent a name"
                                                maxLength={128}
                                                required
                                                value={name}
                                                onChange={(e) =>
                                                    setName(e.target.value)
                                                }
                                            />
                                            <select
                                                aria-label="Program"
                                                value={kind}
                                                onChange={(e) =>
                                                    setKind(e.target.value)
                                                }
                                            >
                                                <option value="mock">
                                                    Cooperative demo
                                                </option>
                                                <option value="waiting">
                                                    Wait & wake demo
                                                </option>
                                                <option value="inference">
                                                    Synthetic inference
                                                </option>
                                                <option value="calculator">
                                                    Calculator · approval
                                                </option>
                                            </select>
                                            <button
                                                className="primary"
                                                disabled={busy}
                                            >
                                                + Create agent
                                            </button>
                                        </form>
                                    </section>
                                    <div
                                        className={
                                            run
                                                ? "process-layout selected"
                                                : "process-layout"
                                        }
                                    >
                                        <section className="panel process-panel">
                                            <div className="panel-heading">
                                                <h2>
                                                    Processes{" "}
                                                    <span className="count">
                                                        {data.runs.length}
                                                    </span>
                                                </h2>
                                                <input
                                                    className="search"
                                                    aria-label="Search agents"
                                                    placeholder="Search name or run ID…"
                                                    value={query}
                                                    onChange={(e) =>
                                                        setQuery(e.target.value)
                                                    }
                                                />
                                            </div>
                                            <div className="filters">
                                                {[
                                                    "All",
                                                    "Running",
                                                    "Ready",
                                                    "Waiting",
                                                    "Suspended",
                                                    "Completed",
                                                    "Failed",
                                                ].map((s) => (
                                                    <button
                                                        key={s}
                                                        className={
                                                            filter === s
                                                                ? "selected"
                                                                : ""
                                                        }
                                                        onClick={() =>
                                                            setFilter(s)
                                                        }
                                                    >
                                                        {s}
                                                    </button>
                                                ))}
                                            </div>
                                            <div className="table-scroll">
                                                <table>
                                                    <thead>
                                                        <tr>
                                                            <th>
                                                                AGENT / RUN ID
                                                            </th>
                                                            <th>STATE</th>
                                                            <th>PRIORITY</th>
                                                            <th>STEPS</th>
                                                            <th>TOKENS</th>
                                                        </tr>
                                                    </thead>
                                                    <tbody>
                                                        {visible.map((r) => (
                                                            <tr
                                                                key={r.run_id}
                                                                className={
                                                                    r.run_id ===
                                                                    selected
                                                                        ? "selected-row"
                                                                        : ""
                                                                }
                                                            >
                                                                <td>
                                                                    <button
                                                                        className="agent-name"
                                                                        onClick={() =>
                                                                            setSelected(
                                                                                r.run_id,
                                                                            )
                                                                        }
                                                                    >
                                                                        {r.name}
                                                                    </button>
                                                                    <small className="mono">
                                                                        {r.run_id.slice(
                                                                            0,
                                                                            12,
                                                                        )}
                                                                        …
                                                                    </small>
                                                                </td>
                                                                <td>
                                                                    <Badge
                                                                        state={
                                                                            r.state
                                                                        }
                                                                    />
                                                                </td>
                                                                <td>
                                                                    <span className="priority">
                                                                        P
                                                                        {
                                                                            r.priority
                                                                        }
                                                                    </span>
                                                                </td>
                                                                <td>
                                                                    {r.step}
                                                                </td>
                                                                <td>
                                                                    {number(
                                                                        r.tokens,
                                                                    )}
                                                                </td>
                                                            </tr>
                                                        ))}
                                                    </tbody>
                                                </table>
                                            </div>
                                            {visible.length === 0 && (
                                                <div className="empty">
                                                    <span>◇</span>
                                                    <h3>
                                                        {data.runs.length
                                                            ? "No matching agents"
                                                            : "Your workspace is ready"}
                                                    </h3>
                                                    <p>
                                                        {data.runs.length
                                                            ? "Try a different state or search."
                                                            : "Create an agent above to see real execution data here."}
                                                    </p>
                                                </div>
                                            )}
                                            <div className="panel-footer">
                                                {visible.length} shown · bounded
                                                retained history
                                                <span>
                                                    Policy:{" "}
                                                    {data.policy.toUpperCase()}
                                                </span>
                                            </div>
                                        </section>
                                        {run && (
                                            <aside className="panel detail">
                                                <div className="panel-heading">
                                                    <h2>Agent inspector</h2>
                                                    <button
                                                        aria-label="Close inspector"
                                                        onClick={() =>
                                                            setSelected("")
                                                        }
                                                    >
                                                        ×
                                                    </button>
                                                </div>
                                                <div className="detail-body">
                                                    <Badge state={run.state} />
                                                    <h3>{run.name}</h3>
                                                    <p className="mono id">
                                                        {run.run_id}
                                                    </p>
                                                    <dl>
                                                        <dt>Program</dt>
                                                        <dd>{run.kind}</dd>
                                                        <dt>Agent ID</dt>
                                                        <dd className="mono id">
                                                            {run.agent_id}
                                                        </dd>
                                                        <dt>Charged tokens</dt>
                                                        <dd>
                                                            {number(run.tokens)}
                                                        </dd>
                                                        <dt>
                                                            Charged cost units
                                                        </dt>
                                                        <dd>
                                                            {number(
                                                                run.cost_units,
                                                            )}
                                                        </dd>
                                                        <dt>Priority</dt>
                                                        <dd>
                                                            <select
                                                                aria-label="Agent priority"
                                                                value={
                                                                    run.priority
                                                                }
                                                                disabled={
                                                                    busy ||
                                                                    terminal(
                                                                        run.state,
                                                                    )
                                                                }
                                                                onChange={(e) =>
                                                                    void control(
                                                                        "priority",
                                                                        Number(
                                                                            e
                                                                                .target
                                                                                .value,
                                                                        ),
                                                                    )
                                                                }
                                                            >
                                                                {Array.from(
                                                                    {
                                                                        length: 10,
                                                                    },
                                                                    (_, i) => (
                                                                        <option
                                                                            key={
                                                                                i
                                                                            }
                                                                            value={
                                                                                i
                                                                            }
                                                                        >
                                                                            {i}
                                                                        </option>
                                                                    ),
                                                                )}
                                                            </select>
                                                        </dd>
                                                    </dl>
                                                    <div className="actions">
                                                        {run.state ===
                                                            "Created" && (
                                                            <button
                                                                className="primary"
                                                                disabled={busy}
                                                                onClick={() =>
                                                                    void control(
                                                                        "start",
                                                                    )
                                                                }
                                                            >
                                                                Start
                                                            </button>
                                                        )}
                                                        {[
                                                            "Running",
                                                            "Ready",
                                                            "Waiting",
                                                        ].includes(
                                                            run.state,
                                                        ) && (
                                                            <button
                                                                disabled={busy}
                                                                onClick={() =>
                                                                    void control(
                                                                        "pause",
                                                                    )
                                                                }
                                                            >
                                                                Pause
                                                            </button>
                                                        )}
                                                        {run.state ===
                                                            "Suspended" && (
                                                            <button
                                                                disabled={busy}
                                                                onClick={() =>
                                                                    void control(
                                                                        "resume",
                                                                    )
                                                                }
                                                            >
                                                                Resume
                                                            </button>
                                                        )}
                                                        {run.state ===
                                                            "Waiting" &&
                                                            !run.approval_pending && (
                                                                <button
                                                                    disabled={
                                                                        busy
                                                                    }
                                                                    onClick={() =>
                                                                        void control(
                                                                            "wake",
                                                                        )
                                                                    }
                                                                >
                                                                    Wake
                                                                </button>
                                                            )}
                                                        {!terminal(
                                                            run.state,
                                                        ) && (
                                                            <button
                                                                className="danger"
                                                                disabled={busy}
                                                                onClick={() =>
                                                                    void control(
                                                                        "cancel",
                                                                    )
                                                                }
                                                            >
                                                                Cancel
                                                            </button>
                                                        )}
                                                    </div>
                                                    {run.pause_requested && (
                                                        <div className="approval-note">
                                                            <strong>
                                                                Pause requested
                                                            </strong>
                                                            <p>
                                                                Suspension takes
                                                                effect at the
                                                                next safe
                                                                boundary. A
                                                                waiting agent
                                                                reaches that
                                                                boundary when it
                                                                is woken.
                                                            </p>
                                                        </div>
                                                    )}
                                                    {run.cancel_requested &&
                                                        !terminal(
                                                            run.state,
                                                        ) && (
                                                            <p className="hint">
                                                                Cancellation
                                                                requested;
                                                                waiting for the
                                                                current step to
                                                                yield.
                                                            </p>
                                                        )}
                                                    {run.failure_code && (
                                                        <p className="error">
                                                            Failure:{" "}
                                                            {run.failure_code}
                                                        </p>
                                                    )}
                                                    {run.approval_pending && (
                                                        <div className="approval-note">
                                                            <strong>
                                                                Approval
                                                                required
                                                            </strong>
                                                            <p>
                                                                Calculator will
                                                                add 2 + 3.
                                                                Review this
                                                                operation in the
                                                                approval inbox.
                                                            </p>
                                                            <button
                                                                onClick={() =>
                                                                    setTab(
                                                                        "Approvals",
                                                                    )
                                                                }
                                                            >
                                                                Review operation
                                                                →
                                                            </button>
                                                        </div>
                                                    )}
                                                    <h4>TOOL PERMISSIONS</h4>
                                                    <p>
                                                        {run.tool_permissions.join(
                                                            ", ",
                                                        ) || "No tool grants"}
                                                    </p>
                                                    <h4>CHECKPOINT</h4>
                                                    <p className="hint">
                                                        This console runs in
                                                        memory. Durable
                                                        checkpoints are managed
                                                        separately.
                                                    </p>
                                                    <h4>EXECUTION HISTORY</h4>
                                                    {detailError && (
                                                        <p
                                                            role="alert"
                                                            className="error"
                                                        >
                                                            {detailError}
                                                        </p>
                                                    )}
                                                    {history?.truncated && (
                                                        <p className="hint">
                                                            Earlier events were
                                                            evicted.
                                                        </p>
                                                    )}
                                                    <ol className="timeline">
                                                        {history?.events.map(
                                                            (e) => (
                                                                <li
                                                                    key={
                                                                        e.sequence
                                                                    }
                                                                >
                                                                    <span className="timeline-dot" />
                                                                    <div>
                                                                        <strong>
                                                                            {e.action.replaceAll(
                                                                                "_",
                                                                                " ",
                                                                            )}
                                                                        </strong>
                                                                        <small>
                                                                            {e.from ||
                                                                                "New"}{" "}
                                                                            →{" "}
                                                                            {
                                                                                e.to
                                                                            }{" "}
                                                                            ·
                                                                            step{" "}
                                                                            {
                                                                                e.step
                                                                            }
                                                                        </small>
                                                                    </div>
                                                                    <span className="sequence">
                                                                        #
                                                                        {
                                                                            e.sequence
                                                                        }
                                                                    </span>
                                                                </li>
                                                            ),
                                                        )}
                                                    </ol>
                                                    {history &&
                                                        history.events
                                                            .length === 100 && (
                                                            <button
                                                                disabled={busy}
                                                                onClick={async () => {
                                                                    try {
                                                                        const next =
                                                                            await request<History>(
                                                                                token,
                                                                                `/api/runs/${selected}/history?after=${history.next_after}`,
                                                                            );
                                                                        setHistory(
                                                                            next,
                                                                        );
                                                                    } catch (e) {
                                                                        setDetailError(
                                                                            (
                                                                                e as Error
                                                                            )
                                                                                .message,
                                                                        );
                                                                    }
                                                                }}
                                                            >
                                                                Next history
                                                                page
                                                            </button>
                                                        )}
                                                    <h4>
                                                        TRACES{" "}
                                                        <span className="count">
                                                            {spans.length}
                                                        </span>
                                                    </h4>
                                                    <p className="hint">
                                                        Latest completed spans.{" "}
                                                        {
                                                            data.telemetry
                                                                .evicted_spans
                                                        }{" "}
                                                        evicted across this
                                                        process.
                                                    </p>
                                                    {spans.map((s) => (
                                                        <div
                                                            className="trace"
                                                            key={s.sequence}
                                                        >
                                                            <strong>
                                                                {s.operation}
                                                            </strong>
                                                            <span>
                                                                {(
                                                                    s.duration_seconds *
                                                                    1000
                                                                ).toFixed(
                                                                    1,
                                                                )}{" "}
                                                                ms · {s.outcome}
                                                            </span>
                                                            <small
                                                                className="mono"
                                                                title={`parent ${s.parent_id}`}
                                                            >
                                                                {s.trace_id}
                                                            </small>
                                                        </div>
                                                    ))}
                                                </div>
                                            </aside>
                                        )}
                                    </div>
                                </>
                            )}
                            {tab === "Approvals" && (
                                <section className="panel">
                                    <div className="panel-heading">
                                        <h2>
                                            Pending requests{" "}
                                            <span className="count">
                                                {pending.length}
                                            </span>
                                        </h2>
                                        <span className="hint">
                                            Exact operation · single use
                                        </span>
                                    </div>
                                    {pending.length === 0 ? (
                                        <div className="empty">
                                            <span>✓</span>
                                            <h3>Nothing waiting for review</h3>
                                            <p>
                                                Restricted tool requests will
                                                appear here before execution.
                                            </p>
                                        </div>
                                    ) : (
                                        pending.map((r) => (
                                            <article
                                                className="approval-card"
                                                key={r.run_id}
                                            >
                                                <div>
                                                    <Badge state="Waiting" />
                                                    <h3>{r.name}</h3>
                                                    <p className="mono">
                                                        {r.run_id}
                                                    </p>
                                                    <p>
                                                        <strong>
                                                            Calculator
                                                        </strong>{" "}
                                                        · Add <code>2 + 3</code>
                                                    </p>
                                                    <p className="hint">
                                                        Read-only calculation.
                                                        Approval binds this run
                                                        and exact arguments,
                                                        expires in one minute,
                                                        and wakes the agent.
                                                    </p>
                                                </div>
                                                <button
                                                    className="primary"
                                                    disabled={busy}
                                                    onClick={() =>
                                                        void mutate(
                                                            `/api/runs/${r.run_id}/control`,
                                                            {
                                                                action: "approve",
                                                            },
                                                        )
                                                    }
                                                >
                                                    Approve & wake
                                                </button>
                                            </article>
                                        ))
                                    )}
                                </section>
                            )}
                            {tab === "Runtime" && (
                                <div className="runtime-grid">
                                    <section className="panel padded">
                                        <p className="eyebrow">SCHEDULER</p>
                                        <h2>Execution policy</h2>
                                        <p>
                                            Change policy when no steps are
                                            active or queued. Suspended and
                                            waiting agents can remain.
                                        </p>
                                        <select
                                            aria-label="Scheduling policy"
                                            value={data.policy}
                                            disabled={
                                                busy ||
                                                data.stats.active > 0 ||
                                                data.stats.queued > 0
                                            }
                                            onChange={(e) =>
                                                void mutate("/api/policy", {
                                                    policy: e.target.value,
                                                })
                                            }
                                        >
                                            <option value="fcfs">
                                                First come, first served
                                            </option>
                                            <option value="rr">
                                                Round robin
                                            </option>
                                            <option value="priority">
                                                Priority with aging
                                            </option>
                                            <option value="token">
                                                Token-aware
                                            </option>
                                        </select>
                                        <p className="hint">
                                            Switching resets round-robin turn
                                            accounting. Token demands remain
                                            simulated admission estimates.
                                        </p>
                                    </section>
                                    <section className="panel padded">
                                        <p className="eyebrow">
                                            RECENT SAMPLES
                                        </p>
                                        <h2>Worker activity</h2>
                                        <svg
                                            viewBox="0 0 580 120"
                                            role="img"
                                            aria-label="Active worker count over recent one-second samples"
                                        >
                                            <path
                                                d="M0 110H580"
                                                stroke="#dce3de"
                                            />
                                            <polyline
                                                fill="none"
                                                stroke="#347d62"
                                                strokeWidth="3"
                                                points={samples
                                                    .map(
                                                        (s, i) =>
                                                            `${(i * 580) / 29},${110 - (s.active / Math.max(data.stats.workers, 1)) * 100}`,
                                                    )
                                                    .join(" ")}
                                            />
                                        </svg>
                                        <p className="hint">
                                            One-second snapshots; short
                                            operations may occur between
                                            samples.
                                        </p>
                                    </section>
                                    <section className="panel padded">
                                        <h2>Usage & retention</h2>
                                        <dl>
                                            <dt>Go heap allocation</dt>
                                            <dd>
                                                {(
                                                    data.system.heap_bytes /
                                                    1048576
                                                ).toFixed(1)}{" "}
                                                MiB
                                            </dd>
                                            <dt>Goroutines</dt>
                                            <dd>{data.system.goroutines}</dd>
                                            <dt>Known inference tokens</dt>
                                            <dd>
                                                {number(data.telemetry.tokens)}
                                            </dd>
                                            <dt>Known cost units</dt>
                                            <dd>
                                                {number(
                                                    data.telemetry.cost_units,
                                                )}
                                            </dd>
                                            <dt>Unknown usage events</dt>
                                            <dd>
                                                {number(
                                                    data.telemetry
                                                        .unknown_usage,
                                                )}
                                            </dd>
                                            <dt>Evicted trace spans</dt>
                                            <dd>
                                                {number(
                                                    data.telemetry
                                                        .evicted_spans,
                                                )}
                                            </dd>
                                        </dl>
                                        <p className="hint">
                                            Inference is synthetic. Cost units
                                            are host-defined; zero does not
                                            represent real provider pricing.
                                        </p>
                                    </section>
                                    <section className="panel padded">
                                        <h2>Observed operations</h2>
                                        {Object.entries(
                                            data.telemetry.operations,
                                        ).length ? (
                                            Object.entries(
                                                data.telemetry.operations,
                                            ).map(([k, v]) => (
                                                <div
                                                    className="operation"
                                                    key={k}
                                                >
                                                    <span>
                                                        {k.replaceAll("_", " ")}
                                                    </span>
                                                    <strong>{v}</strong>
                                                </div>
                                            ))
                                        ) : (
                                            <p className="hint">
                                                No operations recorded yet.
                                            </p>
                                        )}
                                    </section>
                                </div>
                            )}
                            {tab === "Benchmarks" && (
                                <BenchmarkView
                                    data={bench}
                                    error={benchError}
                                />
                            )}
                        </>
                    )}
                    <footer className="page-footer">
                        <span>AIOS / Agent Operating System</span>
                        <span>
                            Local operator scope · no remote Python worker
                            execution
                        </span>
                    </footer>
                </main>
            </div>
        </div>
    );
}
function Metric({
    label,
    value,
    note,
}: {
    label: string;
    value: string;
    note: string;
}) {
    return (
        <div className="metric">
            <p>{label}</p>
            <strong>{value}</strong>
            <small>{note}</small>
        </div>
    );
}
function Badge({ state }: { state: string }) {
    return (
        <span className={`badge ${state.toLowerCase()}`}>
            <i />
            {state}
        </span>
    );
}
function BenchmarkView({
    data,
    error,
}: {
    data: Benchmarks | null;
    error: string;
}) {
    if (error)
        return (
            <p role="alert" className="error">
                {error}
            </p>
        );
    if (!data) return <p>Loading recorded observations…</p>;
    const runtime = data.observations.filter(
        (r) =>
            r.suite === "runtime" &&
            r.agents === 100 &&
            r.workers === 4 &&
            r.provider_capacity === 4 &&
            r.distribution === "uniform",
    );
    const policies = ["direct", "fcfs", "rr", "priority", "token"];
    const context = data.observations.filter(
        (r) => r.suite === "context" && r.budget_bytes === 1024,
    );
    const routing = data.observations.filter((r) => r.suite === "routing");
    return (
        <>
            <div className="evidence-note">
                <strong>RECORDED EVIDENCE</strong>
                <span>
                    {data.recorded} · {data.dataset} · source{" "}
                    {data.source.slice(0, 8)}
                </span>
                <p>
                    These are saved synthetic experiments, not live performance
                    or real-model quality claims. Three repeats do not establish
                    general tail-latency behavior.
                </p>
            </div>
            <section className="panel padded">
                <h2>Scheduling comparison</h2>
                <p>
                    100 agents · 4 workers · 4 provider slots · uniform
                    simulated delays
                </p>
                <table>
                    <thead>
                        <tr>
                            <th>POLICY</th>
                            <th>SAMPLES</th>
                            <th>MEAN ELAPSED</th>
                            <th>CORRECT TASKS</th>
                        </tr>
                    </thead>
                    <tbody>
                        {policies.map((p) => {
                            const rows = runtime.filter((r) => r.policy === p);
                            return (
                                <tr key={p}>
                                    <td>{p.toUpperCase()}</td>
                                    <td>{rows.length}</td>
                                    <td>
                                        {(
                                            rows.reduce(
                                                (n, r) =>
                                                    n + Number(r.elapsed_ns),
                                                0,
                                            ) /
                                            rows.length /
                                            1e6
                                        ).toFixed(2)}{" "}
                                        ms
                                    </td>
                                    <td>
                                        {rows.reduce(
                                            (n, r) => n + Number(r.successful),
                                            0,
                                        )}
                                    </td>
                                </tr>
                            );
                        })}
                    </tbody>
                </table>
            </section>
            <div className="runtime-grid">
                <section className="panel padded">
                    <h2>Context retention</h2>
                    <p>1,024-byte budget · exact source/fact matches</p>
                    <table>
                        <thead>
                            <tr>
                                <th>STRATEGY</th>
                                <th>RETAINED FACTS</th>
                            </tr>
                        </thead>
                        <tbody>
                            {[
                                "full",
                                "window",
                                "tokens",
                                "summary",
                                "summary-lossy",
                                "retrieval",
                            ].map((s) => {
                                const rows = context.filter(
                                    (r) => r.strategy === s,
                                );
                                return (
                                    <tr key={s}>
                                        <td>{s}</td>
                                        <td>
                                            {rows.reduce(
                                                (n, r) =>
                                                    n +
                                                    Number(r.retained_facts),
                                                0,
                                            )}{" "}
                                            /{" "}
                                            {rows.reduce(
                                                (n, r) =>
                                                    n + Number(r.total_facts),
                                                0,
                                            )}
                                        </td>
                                    </tr>
                                );
                            })}
                        </tbody>
                    </table>
                </section>
                <section className="panel padded">
                    <h2>Offline routing</h2>
                    <p>Fictional provider capabilities, latency and cost</p>
                    <table>
                        <thead>
                            <tr>
                                <th>POLICY</th>
                                <th>SUCCESS</th>
                                <th>COST UNITS</th>
                            </tr>
                        </thead>
                        <tbody>
                            {[
                                "fixed",
                                "cheapest",
                                "fastest",
                                "cost-qualified",
                                "latency-qualified",
                            ].map((p) => {
                                const rows = routing.filter(
                                    (r) => r.policy === p,
                                );
                                return (
                                    <tr key={p}>
                                        <td>{p}</td>
                                        <td>
                                            {
                                                rows.filter((r) => r.success)
                                                    .length
                                            }{" "}
                                            / {rows.length}
                                        </td>
                                        <td>
                                            {rows.reduce(
                                                (n, r) =>
                                                    n +
                                                    Number(
                                                        r.simulated_cost_units,
                                                    ),
                                                0,
                                            )}
                                        </td>
                                    </tr>
                                );
                            })}
                        </tbody>
                    </table>
                </section>
            </div>
        </>
    );
}
createRoot(document.getElementById("root")!).render(<App />);
