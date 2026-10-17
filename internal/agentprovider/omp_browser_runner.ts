// Native SDK boundary, not a prompt-based restriction. Kept embedded so the
// daemon owns the complete adapter and never discovers a user extension.
import { readFile } from "node:fs/promises";
import { openSync, ftruncateSync, writeSync } from "node:fs";
import { createHash } from "node:crypto";
import { pathToFileURL } from "node:url";
import { join } from "node:path";

const names = ["browser_observe", "browser_act", "browser_navigate", "browser_status", "browser_stop", "browser_auth_required"];
const config = JSON.parse(await readFile(process.argv[2], "utf8"));
// The installed SDK location is selected at runtime, not at author time.
const load = (file: string) => import(pathToFileURL(join(config.runtime, "src", file)).href);
let session;
let auth;
let connection;
let client;
let wireBoundaryFailed = false;
let responseVerified = false;
let publishFailureEvidence: (() => void) | undefined;

function exact(actual: string[]) {
  if (actual.length !== names.length || new Set(actual).size !== names.length || actual.some(name => !names.includes(name))) {
    throw new Error("native browser registry is not the exact six callbacks");
  }
}

function record(value: unknown): Record<string, unknown> {
  if (!value || typeof value !== "object" || Array.isArray(value)) return {};
  return value as Record<string, unknown>;
}

interface WireModel extends Record<string, unknown> {
  provider: string;
  id: string;
  api: string;
  compat?: Record<string, unknown>;
}

interface WireOptions extends Record<string, unknown> {
  signal?: AbortSignal;
  fetch?: typeof globalThis.fetch;
  onPayload?: (payload: unknown, model?: unknown, signal?: AbortSignal) => unknown | Promise<unknown>;
  onSseEvent?: (event: { data?: string }, model?: unknown) => void;
}

try {
  const pkg = JSON.parse(await readFile(join(config.runtime, "package.json"), "utf8"));
  if (pkg.name !== "@oh-my-pi/pi-coding-agent" || pkg.version !== "18.10.0") throw new Error("unsupported native SDK");
  const sdk = await load("sdk.ts");
  // This dependency is installed beside the runtime-selected SDK, not this repo.
  const core = await import(pathToFileURL(join(config.runtime, "..", "pi-ai", "src", "index.ts")).href);
  const { ModelRegistry } = await load("config/model-registry.ts");
  const { SessionManager } = await load("session/session-manager.ts");
  const settings = sdk.Settings.isolated({
    "memory.backend": "off", "title.refreshOnReplan": false,
    "retry.fallbackChains": {}, "retry.modelFallback": false, "compaction.enabled": false,
    ...(config.evidencePath ? { "retry.enabled": false } : {}),
  });
  auth = await sdk.discoverAuthStorage(config.source, { settings, cwd: config.root });
  const registry = new ModelRegistry(auth, join(config.source, "models.yml"), { settings });
  const selector = typeof config.model === "string" ? /^local\/([^/\\\s\p{Cc}]+)$/u.exec(config.model) : null;
  if (!selector || new TextEncoder().encode(selector[1]).length > 128 || !["off", "minimal", "low", "medium", "high", "xhigh", "max"].includes(config.thinking)) throw new Error("invalid native model policy");
  const model = registry.find("local", selector[1]);
  if (!model || model.provider !== "local" || model.id !== selector[1] || model.api !== "openai-completions") throw new Error("exact configured local model unavailable");
  // Acceptance-only accounting. No arguments, text, reasoning or fingerprints
  // are written. Exact repeats are observations, not error classifications.
  const evidence = config.evidencePath ? {
    requestedModel: config.model, thinking: config.thinking, simulatedModel: false,
    requests: 0, decisionRounds: 0, explicitOff: false, toolNames: names,
    httpAttempts: 0,
    initializationStage: "callback_connect",
    nativeDecisions: [] as { elapsedMs: number; firstEventMs: number | null; verified: boolean; usage: Record<string, number> | null }[],
    callbackTimings: [] as { tool: string; elapsedMs: number; outcome: string }[],
    returnedModels: [] as string[], reasoningCharacters: 0,
    wireBoundaryFailed: false,
    browserCalls: 0, repeatedCallbackRequests: 0, repeatedExactActions: 0,
    callbacks: Object.fromEntries(names.map(name => [name, { attempted: 0, completed: 0, refused: 0, failed: 0 }])),
  } : undefined;
  const returnedModels = evidence ? new Set<string>() : undefined;
  const callbackFingerprints = evidence ? new Set<string>() : undefined;
  const actionFingerprints = evidence ? new Set<string>() : undefined;
  let evidenceFailed = false;
  const evidenceFD = evidence ? openSync(config.evidencePath, "wx", 0o600) : undefined;
  const publishEvidence = () => {
    if (!evidence) return;
    try {
      evidence.returnedModels = [...returnedModels!];
      const bytes = Buffer.from(JSON.stringify(evidence));
      let offset = 0;
      while (offset < bytes.length) offset += writeSync(evidenceFD!, bytes, offset, bytes.length - offset, offset);
      ftruncateSync(evidenceFD!, bytes.length);
    } catch {
      evidenceFailed = true;
      throw new Error("native acceptance evidence write failed");
    }
  };
  publishFailureEvidence = publishEvidence;
  // Object key order is irrelevant; ref values and every other argument are
  // preserved exactly. Refreshed refs are never normalized into one operation.
  const canonical = (value: unknown): string => {
    if (Array.isArray(value)) return `[${value.map(canonical).join(",")}]`;
    if (value && typeof value === "object") return `{${Object.keys(value).sort().map(key => `${JSON.stringify(key)}:${canonical(record(value)[key])}`).join(",")}}`;
    return JSON.stringify(value) ?? "undefined";
  };
  const admitCallback = (name: string, args: Record<string, unknown>) => {
    if (!evidence) return;
    evidence.browserCalls++;
    evidence.callbacks[name].attempted++;
    const fingerprint = createHash("sha256").update(name).update("\0").update(canonical(args)).digest("hex");
    if (callbackFingerprints!.has(fingerprint)) evidence.repeatedCallbackRequests++;
    callbackFingerprints!.add(fingerprint);
    if (name === "browser_act") {
      if (actionFingerprints!.has(fingerprint)) evidence.repeatedExactActions++;
      actionFingerprints!.add(fingerprint);
    }
    publishEvidence();
  };
  publishEvidence();
  let tools;
  let invoked: string[] = [];
  if (config.selfTest) {
    tools = names.map(name => ({ name, label: name, description: name, parameters: { type: "object", properties: {} }, execute: async () => {
      invoked.push(name); return { content: [{ type: "text", text: "approved callback" }], details: {} };
    } }));
  } else {
    client = await load("mcp/client.ts");
    connection = await client.connectToServer("codebridge", {
      type: "stdio", command: config.server.command[0], args: config.server.command.slice(1),
      env: { ...config.server.environment, CODEBRIDGE_P20_QUALIFICATION_KEY: "" },
    }, { onRequest: async (method: string) => {
      if (method === "ping") return {};
      if (method === "roots/list") return { roots: [] };
      throw new Error("unsupported callback request");
    } });
    const listed = await client.listTools(connection);
    if (evidence) evidence.initializationStage = "callback_registry";
    exact(listed.map((tool: { name: string }) => tool.name));
    tools = listed.map((tool: { name: string; description?: string; inputSchema: unknown }) => ({ name: tool.name, label: tool.name, description: tool.description ?? tool.name,
      parameters: tool.inputSchema,
      execute: async (_id: string, args: Record<string, unknown>, _onUpdate: unknown, _context: unknown, signal?: AbortSignal) => {
        if (evidenceFailed || wireBoundaryFailed || !responseVerified || session.model?.provider !== model.provider || session.model?.id !== model.id || session.model?.api !== model.api || session.thinkingLevel !== config.thinking) throw new Error("unverified native response cannot invoke browser authority");
        admitCallback(tool.name, args);
        const started = performance.now();
        let outcome = "failed";
        let result;
        try {
          result = await client.callTool(connection, tool.name, args, { signal });
        } catch {
          if (evidence) { evidence.callbacks[tool.name].failed++; publishEvidence(); }
          throw new Error("native browser callback failed");
        } finally {
          if (evidence) {
            if (result) outcome = result.isError === true ? "refused" : "completed";
            evidence.callbackTimings.push({ tool: tool.name, elapsedMs: performance.now() - started, outcome });
            publishEvidence();
          }
        }
        if (evidence) {
          evidence.callbacks[tool.name].completed++;
          if (result.isError === true) evidence.callbacks[tool.name].refused++;
          publishEvidence();
        }
        return { content: result.content, details: { isError: result.isError === true }, isError: result.isError === true };
      },
    }));
  }
  if (evidence) evidence.initializationStage = "session_create";
  const created = await sdk.createAgentSession({
    cwd: config.root, agentDir: config.state, settings, modelRegistry: registry, authStorage: auth, model,
    thinkingLevel: config.thinking, scopedModels: [{ model, thinkingLevel: config.thinking }],
    sessionManager: SessionManager.create(config.root, join(config.state, "sessions")),
    restrictToolNames: true, allowRestrictedCustomTools: true, toolNames: names, customTools: tools,
    disableExtensionDiscovery: true, additionalExtensionPaths: [], preloadedPreparedExtensions: [], extensions: [],
    enableMCP: false, enableLsp: false, enableIrc: false, skipPythonPreflight: true,
    contextFiles: [], skills: [], rules: [], promptTemplates: [], spawns: "", autoTitle: false,
    cacheWarming: false, hasUI: false, autoApprove: true,
    ...(config.selfTest ? { getApiKey: () => "simulated-native-dispatch-test" } : {}),
  });
  session = created.session;
  if (evidence) evidence.initializationStage = "session_boundary";
  // Restricted SDK sessions deliberately have no MCP manager; this adapter
  // owns the one transport and must retire it before native RPC exits.
  const disposeNative = session.dispose.bind(session);
  session.dispose = async () => {
    if (connection && client) {
      const owned = connection;
      connection = undefined;
      await client.disconnectServer(owned);
    }
    await disposeNative();
  };
  exact(session.getAllToolInfos().map((tool: { name: string }) => tool.name));
  exact(session.getEnabledToolNames());
  exact(session.getActiveToolNames());
  if (created.mcpManager || session.getMountedXdevToolNames().length !== 0 || session.model?.provider !== "local" || session.model?.id !== model.id || session.model?.api !== model.api || session.thinkingLevel !== config.thinking) {
    throw new Error("native browser boundary identity mismatch");
  }
  if (config.selfTest) {
    // Simulated model output; the installed native session/agent dispatches it.
    // Every unauthorized name must receive an error result, never execution.
    const denied = ["bash", "read", "write", "edit", "computer", "browser", "recall", "memory", "task", "eval", "plugin_tool", "mcp_extra_attack"];
    let turn = 0;
    const calls = [...denied, ...names];
    session.agent.streamFn = () => {
      const stream = new core.AssistantMessageEventStream();
      const message = { role: "assistant", content: turn++ === 0 ? calls.map((name, index) => ({ type: "toolCall", id: `negative-${index}`, name, arguments: { path: "/nonexistent/project", command: "touch forbidden" } })) : [{ type: "text", text: "done" }],
        api: model.api, provider: model.provider, model: model.id,
        usage: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0, totalTokens: 0, cost: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0, total: 0 } },
        stopReason: turn === 1 ? "toolUse" : "stop", timestamp: Date.now() };
      queueMicrotask(() => { stream.push({ type: "done", reason: message.stopReason, message }); stream.end(message); });
      return stream;
    };
    await session.prompt("exercise native restricted callback dispatch");
    const results = session.messages.filter((message: { role: string }) => message.role === "toolResult");
    for (const name of denied) {
      if (!results.some((result: { toolName: string; isError: boolean; content: { text?: string }[] }) => result.toolName === name && result.isError && result.content.some(part => part.text?.includes("not found")))) throw new Error("unauthorized dispatch did not fail closed");
    }
    exact(invoked);
    console.log(JSON.stringify({ status: "pass", nativeDispatch: true, simulatedModel: true, model: `${session.model.provider}/${session.model.id}`, thinking: session.thinkingLevel, denied, approved: invoked }));
    await session.dispose();
    auth.close();
    process.exit(0);
  }
  // SDK metadata refresh may replace the selected model. Reassert the binding
  // on every dispatch while preserving the installed stream implementation.
  const nativeStream = session.agent.streamFn;
  const failWireBoundary = (abort: AbortController): never => {
    wireBoundaryFailed = true;
    if (evidence) evidence.wireBoundaryFailed = true;
    publishEvidence();
    abort.abort();
    throw new Error("native response violated exact model boundary");
  };
  session.agent.streamFn = (streamModel: WireModel, context: unknown, options: WireOptions = {}) => {
    if (evidenceFailed || wireBoundaryFailed) throw new Error("native boundary or acceptance evidence already failed");
    responseVerified = false;
    let responseModelSeen = false;
    const started = performance.now();
    let firstEventMs: number | null = null;
    let rawUsage: Record<string, number> | null = null;
    const abort = new AbortController();
    const signal = options.signal ? AbortSignal.any([options.signal, abort.signal]) : abort.signal;
    if (streamModel.provider !== "local" || streamModel.id !== model.id || streamModel.api !== "openai-completions" || session.model?.provider !== "local" || session.model?.id !== model.id || session.model?.api !== model.api || session.thinkingLevel !== config.thinking) {
      throw new Error("native request model policy changed");
    }
    if (options.reasoning !== session.agent.state.thinkingLevel || Boolean(options.disableReasoning) !== Boolean(session.agent.state.disableReasoning)) throw new Error("native request thinking binding changed");
    exact(session.getAllToolInfos().map((tool: { name: string }) => tool.name));
    exact(session.getEnabledToolNames());
    exact(session.getActiveToolNames());
    const native = nativeStream(streamModel, context, {
      ...options, signal,
      ...(evidence ? { maxTokens: Math.min(Number(model.maxTokens) || 2048, 2048) } : {}),
      ...(evidence ? { fetch: async (input: Parameters<typeof fetch>[0], init?: Parameters<typeof fetch>[1]) => {
        if (evidenceFailed || wireBoundaryFailed || evidence.httpAttempts >= 5 || signal.aborted) {
          abort.abort();
          throw new Error("native acceptance HTTP attempt limit reached or cancelled");
        }
        try {
          evidence.httpAttempts++;
          publishEvidence();
          const response = await (options.fetch ?? globalThis.fetch)(input, { ...init, redirect: "error" });
          // The pinned SDK retries HTTP internally. Abort the owned signal on
          // failure so no hidden transport retry can outlive this admission.
          if (!response.ok) abort.abort();
          return response;
        } catch {
          abort.abort();
          throw new Error("native acceptance transport failed");
        }
      } } : {}),
      onPayload: async (payload: unknown, requestModel: unknown, signal: AbortSignal) => {
        const replacement = await options.onPayload?.(payload, requestModel, signal);
        const body = record(replacement === undefined ? payload : replacement);
        if (body.model !== model.id) throw new Error("native request model binding changed");
        if (!Array.isArray(body.tools)) throw new Error("native callback registry missing from request");
        exact(body.tools.map(tool => {
          const name = record(record(tool).function).name;
          if (typeof name !== "string") throw new Error("native callback name missing");
          return name;
        }));
        if (evidence && config.thinking === "medium" && (body.reasoning_effort !== "medium" || record(body.thinking).type === "disabled")) throw new Error("native acceptance thinking binding changed");
        if (evidence) {
          // Explicit isolated qualification only; never add a billing engine or
          // alter ordinary Provider execution. Refuse before the sixth send.
          if (evidence.requests >= 5) throw new Error("native acceptance request limit reached");
          const outputLimit = body.max_completion_tokens ?? body.max_tokens;
          if (!Number.isSafeInteger(outputLimit) || Number(outputLimit) < 1 || Number(outputLimit) > 2048) throw new Error("native acceptance output limit missing or excessive");
          evidence.requests++;
          evidence.explicitOff = record(body.thinking).type === "disabled" || body.reasoning_effort === "none";
        }
        publishEvidence();
        return replacement;
      },
      onSseEvent: (event: { data?: string }, requestModel: unknown) => {
        options.onSseEvent?.(event, requestModel);
        if (firstEventMs === null) firstEventMs = performance.now() - started;
        if (event.data === "[DONE]") { publishEvidence(); return; }
        if (!event.data) return;
        let parsed: unknown;
        try { parsed = JSON.parse(event.data); } catch { return; }
        const chunk = record(parsed);
        if (typeof chunk.model === "string") {
          if (chunk.model !== model.id) failWireBoundary(abort);
          returnedModels?.add(chunk.model);
          responseModelSeen = true;
        }
        const choices = evidence && Array.isArray(chunk.choices) ? chunk.choices.map(record) : [];
        if (evidence) {
          if (chunk.usage && typeof chunk.usage === "object") {
            const usage = record(chunk.usage);
            // Streaming snapshots are cumulative: retain the latest, never sum
            // every SSE chunk or fabricate usage from SDK zero defaults.
            rawUsage = {};
            for (const field of ["prompt_tokens", "completion_tokens", "total_tokens", "prompt_cache_hit_tokens", "prompt_cache_miss_tokens"]) {
              if (typeof usage[field] === "number" && Number.isFinite(usage[field]) && Number(usage[field]) >= 0) rawUsage[field] = Number(usage[field]);
            }
            const cached = record(usage.prompt_tokens_details).cached_tokens;
            const reasoning = record(usage.completion_tokens_details).reasoning_tokens;
            if (typeof cached === "number" && Number.isFinite(cached) && cached >= 0) rawUsage.cached_tokens = cached;
            if (typeof reasoning === "number" && Number.isFinite(reasoning) && reasoning >= 0) rawUsage.reasoning_tokens = reasoning;
          }
          for (const choice of choices) {
            for (const field of ["reasoning_content", "reasoning", "reasoning_text"]) {
              const text = record(choice.delta)[field] ?? record(choice.message)[field];
              if (typeof text === "string") evidence.reasoningCharacters += text.length;
            }
          }
          if (chunk.usage || choices.some(choice => choice.finish_reason)) publishEvidence();
        }
      },
    });
    // No speculative callback effect may precede the complete wire check.
    // Keep native events, but never release an unverified terminal decision.
    const guarded = new core.AssistantMessageEventStream();
    void (async () => {
      try {
        const resolvedNative = await native;
        let terminal;
        for await (const event of resolvedNative) {
          if (event.type === "done") {
            if (wireBoundaryFailed || !responseModelSeen || event.message.provider !== model.provider || event.message.model !== model.id || event.message.api !== model.api) {
              failWireBoundary(abort);
            }
            terminal = event;
          } else {
            guarded.push(event);
          }
        }
        if (evidenceFailed || wireBoundaryFailed || !terminal || signal.aborted) failWireBoundary(abort);
        if (evidence) {
          evidence.decisionRounds++;
          evidence.nativeDecisions.push({ elapsedMs: performance.now() - started, firstEventMs, verified: true, usage: rawUsage });
          publishEvidence();
        }
        responseVerified = true;
        guarded.push(terminal);
        guarded.end();
      } catch {
        wireBoundaryFailed = true;
        responseVerified = false;
        if (evidence) evidence.wireBoundaryFailed = true;
        if (evidence) evidence.nativeDecisions.push({ elapsedMs: performance.now() - started, firstEventMs, verified: false, usage: rawUsage });
        try { publishEvidence(); } catch { /* Preserve the fail-closed terminal event. */ }
        abort.abort();
        guarded.fail(new Error("native response failed exact model verification"));
      }
    })();
    return guarded;
  };
  const rpc = await load("modes/rpc/rpc-mode.ts");
  if (evidence) evidence.initializationStage = "rpc";
  await rpc.runRpcMode(session, { headless: true });
} catch {
  try { publishFailureEvidence?.(); } catch { /* Preserve sanitized failure. */ }
  // Do not forward native exception text: config/transport errors can carry
  // credentials. The daemon treats missing RPC binding as provider failure.
  if (session) await session.dispose().catch(() => {});
  if (connection && client) await client.disconnectServer(connection).catch(() => {});
  if (auth) auth.close();
  process.stderr.write("OMP restricted browser initialization failed\n");
  process.exit(1);
}
