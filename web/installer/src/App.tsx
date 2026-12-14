import { useEffect, useState } from "react";
import {
  createWire,
  RPC,
  type Wire,
  type RPCCall,
  type RPCResponse,
} from "@ezenki/deploy-commander-installer-interface";
import {
  CommanderConnectionBlock,
  type CommanderConnectionApproval,
} from "@ezenki/deploy-commander-connection-block-react";
import { CorvoConnectionSection } from "@ezenki/corvo-connection-react";
import { buildDeployRun, findOAuthResource, commanderConnectionOptions } from "./deployment";
import { corvoSettings, DEFAULT_CALLBACK_PORT } from "./corvo";

type Runtime = { wire: Wire; managerId: string; error?: string };
type SavedSelections = {
  commanderConnectionId?: string;
  commanderResourceId?: string;
  commanderNetwork?: string;
  commanderAPIURL?: string;
  corvoConnectionIds?: string[];
  operationId?: string;
};
const STORAGE_KEY = "oauth-manager-installer-v1";

function readSelections(): SavedSelections {
  try {
    return JSON.parse(localStorage.getItem(STORAGE_KEY) ?? "{}");
  } catch {
    return {};
  }
}

function persistSelections(value: SavedSelections) {
  localStorage.setItem(STORAGE_KEY, JSON.stringify(value));
}

function newUUID(): string {
  return crypto.randomUUID();
}

export function App() {
  const [runtime, setRuntime] = useState<Runtime>();
  const [saved, setSaved] = useState<SavedSelections>(() => {
    const current = readSelections();
    if (!current.operationId) {
      current.operationId = newUUID();
      persistSelections(current);
    }
    return current;
  });
  const [resource, setResource] = useState<{
    id: string;
    metadata: Record<string, unknown>;
  } | null>(null);
  const [stateTTL, setStateTTL] = useState("15m");
  const [managerPort, setManagerPort] = useState(8080);
  const [extensionPort, setExtensionPort] = useState(8082);
  const [callbackPort, setCallbackPort] = useState(DEFAULT_CALLBACK_PORT);
  const [returnURLs, setReturnURLs] = useState("");
  const [allowCallbackChange, setAllowCallbackChange] = useState(false);
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState("");
  const [corvoConnectionIds, setCorvoConnectionIds] = useState<readonly string[]>(
    saved.corvoConnectionIds ?? [],
  );

  useEffect(() => {
    let live = true;
    let mountedWire: Wire | undefined;
    async function start() {
      const wire = createWire(
        async (call: RPCCall): Promise<RPCResponse> => ({
          ok: false,
          error: { message: `Unsupported interface request: ${call.request}` },
        }),
      );
      mountedWire = wire;
      try {
        const caller = RPC.SetupRPCCaller(wire);
        const managerId = await caller.getManager();
        const oauthResource = await findOAuthResource(wire, managerId);
        if (live) {
          setResource(oauthResource);
          setRuntime({ wire, managerId });
        } else wire.end();
      } catch (error) {
        wire.end();
        if (live)
          setRuntime({
            wire,
            managerId: "",
            error:
              error instanceof Error ? error.message : "Could not initialize Deploy Commander.",
          });
      }
    }
    void start();
    return () => {
      live = false;
      mountedWire?.end();
    };
    // Wire must be initialized once for this mounted interface.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const operationId = saved.operationId!;

  const handleApproved = (next: CommanderConnectionApproval) => {
    const value = {
      ...saved,
      commanderConnectionId: next.connection.id,
      commanderResourceId: next.connection.resource,
      commanderNetwork: next.platform_connection.data.network,
      commanderAPIURL: managerAPIURL(next.manager_api),
    };
    setSaved(value);
    persistSelections(value);
  };

  const changeCorvoIds = (ids: readonly string[]) => {
    setCorvoConnectionIds(ids);
    const value = { ...saved, corvoConnectionIds: [...ids] };
    setSaved(value);
    persistSelections(value);
  };

  const runInstall = async () => {
    if (
      !runtime?.wire ||
      !saved.commanderConnectionId ||
      !saved.commanderResourceId ||
      !saved.commanderNetwork ||
      !saved.commanderAPIURL ||
      corvoConnectionIds.length !== 1
    ) {
      setMessage(
        "Approve a Commander connection and select one Corvo callback route before deploying.",
      );
      return;
    }
    setBusy(true);
    setMessage("");
    try {
      await buildDeployRun(runtime.wire, {
        managerId: runtime.managerId,
        commanderConnectionId: saved.commanderConnectionId,
        commanderResourceId: saved.commanderResourceId,
        commanderNetwork: saved.commanderNetwork,
        commanderAPIURL: saved.commanderAPIURL,
        corvoConnectionId: corvoConnectionIds[0],
        managerPort,
        extensionPort,
        callbackPort,
        stateTTL,
        allowedReturnURLs: returnURLs
          .split(/\r?\n/)
          .map((value) => value.trim())
          .filter(Boolean),
        allowCallbackChange,
      });
      setMessage("Deployment was submitted to the default queue.");
    } catch (error) {
      setMessage(error instanceof Error ? error.message : "Deployment could not be submitted.");
    } finally {
      setBusy(false);
    }
  };

  if (!runtime)
    return (
      <main className="installer-loading mx-auto max-w-3xl p-8">
        Connecting to Deploy Commander…
      </main>
    );
  if (runtime.error)
    return <main className="installer-error mx-auto max-w-3xl p-8">{runtime.error}</main>;

  const corvo = corvoSettings(
    runtime.managerId,
    operationId,
    callbackPort,
    resource?.metadata.corvo_resource_id as string | undefined,
  );
  const commanderOptions = commanderConnectionOptions(extensionPort);

  return (
    <main className="installer-page mx-auto max-w-4xl space-y-8 p-6 md:p-10">
      <header>
        <p className="installer-eyebrow text-sm font-semibold uppercase tracking-wide">
          Deploy Commander
        </p>
        <h1 className="mt-2 text-3xl font-bold">Set up OAuth Manager</h1>
        <p className="installer-description mt-3 max-w-2xl">
          Connect the extension endpoint and approve a stable HTTPS callback route through Corvo.
        </p>
      </header>
      <section className="rounded-xl border border-slate-200 bg-white p-5 shadow-sm">
        <h2 className="text-xl font-semibold">1. Commander extension connection</h2>
        <p className="installer-section-description my-3 text-sm">
          The connection registers OAuth commands at extension port {extensionPort}.
        </p>
        <div data-dcmsdk-theme="light">
          <CommanderConnectionBlock
            wire={runtime.wire}
            options={commanderOptions}
            onApproved={handleApproved}
          />
        </div>
        {saved.commanderConnectionId && (
          <p className="mt-3 text-sm text-emerald-700">
            Approved connection {saved.commanderConnectionId}
          </p>
        )}
      </section>
      <section className="rounded-xl border border-slate-200 bg-white p-5 shadow-sm">
        <h2 className="text-xl font-semibold">2. Public Corvo callback</h2>
        <p className="installer-section-description my-3 text-sm">
          Corvo selects the base domain. The manager UUID is the exact host label; only OAuth
          callback paths reach port {callbackPort}.
        </p>
        <CorvoConnectionSection
          wire={runtime.wire}
          settings={corvo}
          connectionIds={corvoConnectionIds}
          onConnectionIdsChange={changeCorvoIds}
        />
      </section>
      <section className="rounded-xl border border-slate-200 bg-white p-5 shadow-sm">
        <h2 className="text-xl font-semibold">3. Deployment settings</h2>
        <div className="mt-4 grid gap-4 sm:grid-cols-3">
          <NumberField label="Manager port" value={managerPort} onChange={setManagerPort} />
          <NumberField label="Extension port" value={extensionPort} onChange={setExtensionPort} />
          <NumberField label="Callback port" value={callbackPort} onChange={setCallbackPort} />
        </div>
        <label className="mt-4 block text-sm font-medium">
          OAuth state lifetime
          <input
            className="mt-1 block w-full rounded-md border border-slate-300 p-2"
            value={stateTTL}
            onChange={(event) => setStateTTL(event.target.value)}
          />
        </label>
        <label className="mt-4 block text-sm font-medium">
          Allowed return URLs, one exact HTTPS URL per line
          <textarea
            className="mt-1 block min-h-24 w-full rounded-md border border-slate-300 p-2 font-mono text-sm"
            value={returnURLs}
            onChange={(event) => setReturnURLs(event.target.value)}
            placeholder="https://app.example.com/oauth/complete"
          />
        </label>
        <label className="mt-4 flex items-start gap-2 text-sm">
          <input
            type="checkbox"
            checked={allowCallbackChange}
            onChange={(event) => setAllowCallbackChange(event.target.checked)}
          />
          I confirm providers may need their registered redirect URLs updated if the public callback
          hostname changes.
        </label>
        <div className="mt-6 flex flex-wrap items-center gap-3">
          <button
            type="button"
            disabled={busy}
            onClick={() => void runInstall()}
            className="rounded-lg bg-indigo-700 px-5 py-2.5 font-semibold text-white hover:bg-indigo-800 disabled:opacity-50"
          >
            {busy ? "Submitting…" : "Deploy OAuth Manager"}
          </button>
          <span role="status" className="text-sm text-slate-800">
            {message}
          </span>
        </div>
        <p className="mt-4 text-xs text-slate-600">
          Application image and standard Deploy Commander runner are release-managed defaults. Ports
          are private container listeners; Corvo exposes only the callback listener.
        </p>
      </section>
    </main>
  );
}

function NumberField({
  label,
  value,
  onChange,
}: {
  label: string;
  value: number;
  onChange(value: number): void;
}) {
  return (
    <label className="block text-sm font-medium">
      {label}
      <input
        type="number"
        min={1}
        max={65535}
        className="mt-1 block w-full rounded-md border border-slate-300 p-2"
        value={value}
        onChange={(event) => onChange(Number(event.target.value))}
      />
    </label>
  );
}

function managerAPIURL(endpoint: CommanderConnectionApproval["manager_api"]): string {
  const url = new URL(`${endpoint.tls ? "https" : "http"}://${endpoint.host}:${endpoint.port}`);
  if (url.username || url.password || url.search || url.hash)
    throw new Error("Commander supplied an invalid manager API endpoint.");
  return `${url.origin}/api/v1`;
}
