// Native SDK boundary, not a prompt-based restriction. Kept embedded so the
// daemon owns the complete adapter and never discovers a user extension.
import { readFile } from "node:fs/promises";
import { writeFileSync } from "node:fs";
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
    "retry.fallbackChains": {}, "compaction.enabled": false,
  });
  auth = await sdk.discoverAuthStorage(config.source, { settings, cwd: config.root });
  const registry = new ModelRegistry(auth, join(config.source, "models.yml"), { settings });
  const selector = typeof config.model === "string" ? /^local\/([^/\\\s\p{Cc}]+)$/u.exec(config.model) : null;
  if (!selector || new TextEncoder().encode(selector[1]).length > 128 || !["off", "minimal", "low", "medium", "high", "xhigh", "max"].includes(config.thinking)) throw new Error("invalid native model policy");
  const model = registry.find("local", selector[1]);
  if (!model || model.provider !== "local" || model.id !== selector[1] || model.api !== "openai-completions") throw new Error("exact configured local model unavailable");
  let tools;
  let invoked: string[] = [];
  if (config.selfTest) {
    tools = names.map(name => ({ name, label: name, description: name, parameters: { type: "object", properties: {} }, execute: async () => {
      invoked.push(name); return { content: [{ type: "text", text: "approved callback" }], details: {} };
    } }));
  } else {
    client = await load("mcp/client.ts");
    connection = await client.connectToServer("codebridge", {
      type: "stdio", command: config.server.command[0], args: config.server.command.slice(1), env: config.server.environment,
    }, { onRequest: async (method: string) => {
      if (method === "ping") return {};
      if (method === "roots/list") return { roots: [] };
      throw new Error("unsupported callback request");
    } });
    const listed = await client.listTools(connection);
    exact(listed.map((tool: { name: string }) => tool.name));
    tools = listed.map((tool: { name: string; description?: string; inputSchema: unknown }) => ({ name: tool.name, label: tool.name, description: tool.description ?? tool.name,
      parameters: tool.inputSchema,
      execute: async (_id: string, args: Record<string, unknown>, _onUpdate: unknown, _context: unknown, signal?: AbortSignal) => {
        if (wireBoundaryFailed || !responseVerified || session.model?.provider !== model.provider || session.model?.id !== model.id || session.model?.api !== model.api || session.thinkingLevel !== config.thinking) throw new Error("unverified native response cannot invoke browser authority");
        const result = await client.callTool(connection, tool.name, args, { signal });
        return { content: result.content, details: { isError: result.isError === true }, isError: result.isError === true };
      },
    }));
  }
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
  const returnedModels = new Set<string>();
  const evidence = { requestedModel: config.model, thinking: config.thinking, simulatedModel: false,
    requests: 0, explicitOff: false, toolNames: names, returnedModels: [] as string[],
    reasoningCharacters: 0, reasoningTokens: undefined as number | undefined, wireBoundaryFailed: false };
  const publishEvidence = () => {
    if (config.evidencePath) {
      evidence.returnedModels = [...returnedModels];
      writeFileSync(config.evidencePath, JSON.stringify(evidence), { mode: 0o600 });
    }
  };
  const failWireBoundary = (abort: AbortController): never => {
    wireBoundaryFailed = true;
    evidence.wireBoundaryFailed = true;
    publishEvidence();
    abort.abort();
    throw new Error("native response violated exact model boundary");
  };
  session.agent.streamFn = (streamModel: WireModel, context: unknown, options: WireOptions = {}) => {
    if (wireBoundaryFailed) throw new Error("native wire boundary already failed");
    responseVerified = false;
    let responseModelSeen = false;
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
        evidence.requests++;
        evidence.explicitOff = record(body.thinking).type === "disabled" || body.reasoning_effort === "none";
        publishEvidence();
        return replacement;
      },
      onSseEvent: (event: { data?: string }, requestModel: unknown) => {
        options.onSseEvent?.(event, requestModel);
        if (event.data === "[DONE]") { publishEvidence(); return; }
        if (!event.data) return;
        let parsed: unknown;
        try { parsed = JSON.parse(event.data); } catch { return; }
        const chunk = record(parsed);
        if (typeof chunk.model === "string") {
          if (chunk.model !== model.id) failWireBoundary(abort);
          returnedModels.add(chunk.model);
          responseModelSeen = true;
        }
        const choices = Array.isArray(chunk.choices) ? chunk.choices.map(record) : [];
        for (const choice of choices) {
          for (const field of ["reasoning_content", "reasoning", "reasoning_text"]) {
            const text = record(choice.delta)[field] ?? record(choice.message)[field];
            if (typeof text === "string") evidence.reasoningCharacters += text.length;
          }
        }
        const tokens = record(record(chunk.usage).completion_tokens_details).reasoning_tokens;
        if (typeof tokens === "number") evidence.reasoningTokens = tokens;
        if (chunk.usage || choices.some(choice => choice.finish_reason)) publishEvidence();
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
        if (wireBoundaryFailed || !terminal || signal.aborted) failWireBoundary(abort);
        responseVerified = true;
        guarded.push(terminal);
        guarded.end();
      } catch {
        wireBoundaryFailed = true;
        responseVerified = false;
        evidence.wireBoundaryFailed = true;
        publishEvidence();
        abort.abort();
        guarded.fail(new Error("native response failed exact model verification"));
      }
    })();
    return guarded;
  };
  const rpc = await load("modes/rpc/rpc-mode.ts");
  await rpc.runRpcMode(session, { headless: true });
} catch {
  // Do not forward native exception text: config/transport errors can carry
  // credentials. The daemon treats missing RPC binding as provider failure.
  if (session) await session.dispose().catch(() => {});
  if (connection && client) await client.disconnectServer(connection).catch(() => {});
  if (auth) auth.close();
  process.stderr.write("OMP restricted browser initialization failed\n");
  process.exit(1);
}
