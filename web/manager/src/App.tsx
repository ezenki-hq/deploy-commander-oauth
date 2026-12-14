import { useCallback, useEffect, useState } from "react";
import type { Wire, Caller } from "@ezenki/deploy-commander-installer-interface";
import { api, getAllAuthorizations, type AuthorizationStatus, type RemovalResult } from "./api";
import { AuthorizationFlow } from "./AuthorizationFlow";

type TokenManager = Awaited<ReturnType<typeof Caller.generateTokenManager>>;
type Props = {
  wire: Wire;
  managerId: string;
  tokenManager: TokenManager;
  callingManager: string | null;
  metadata: unknown;
};
const ERROR_LABELS: Record<string, string> = {
  network_error: "Provider could not be reached",
  rate_limited: "Provider rate limit reached",
  provider_unavailable: "Provider is temporarily unavailable",
  invalid_grant: "Provider rejected the refresh token",
  invalid_client: "Provider rejected the client credentials",
  invalid_response: "Provider returned an invalid response",
  missing_refresh_token: "No refresh token is available",
};

export function App({ wire, managerId, tokenManager, callingManager, metadata }: Props) {
  const [token, setToken] = useState(tokenManager.getToken());
  const [callbackBaseURL, setCallbackBaseURL] = useState("");
  const [items, setItems] = useState<AuthorizationStatus[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [removing, setRemoving] = useState<string | null>(null);

  useEffect(() => {
    const onUpdate = (next: string) => setToken(next);
    tokenManager.addTokenUpdateEvent(onUpdate);
    return () => {
      tokenManager.removeTokenUpdateEvent(onUpdate);
      tokenManager.dispose();
      wire.end();
    };
  }, [tokenManager, wire]);

  const reload = useCallback(
    async (activeToken = token) => {
      const controller = new AbortController();
      setLoading(true);
      setError("");
      try {
        const [config, authorizations] = await Promise.all([
          api<{ callback_base_url: string }>(activeToken, "/api/v1/oauth/config", {
            signal: controller.signal,
          }),
          getAllAuthorizations(activeToken, controller.signal),
        ]);
        setCallbackBaseURL(config.callback_base_url);
        setItems(authorizations);
      } catch (cause) {
        setError(cause instanceof Error ? cause.message : "Authorizations could not be loaded.");
      } finally {
        setLoading(false);
      }
    },
    [token],
  );
  useEffect(() => {
    void reload(token);
  }, [reload, token]);

  if (callingManager && isAuthorizationFlow(metadata)) {
    return (
      <AuthorizationFlow
        wire={wire}
        managerId={managerId}
        callingManagerId={callingManager}
        token={token}
        attempt={metadata}
      />
    );
  }

  const remove = async (authorization: AuthorizationStatus) => {
    if (
      !window.confirm(
        `Remove “${authorization.token_name}” for calling manager ${authorization.calling_manager_id}?`,
      )
    )
      return;
    setRemoving(authorization.authorization_id);
    setNotice("");
    try {
      const result = await api<RemovalResult>(
        token,
        `/api/v1/oauth/authorizations/${authorization.authorization_id}`,
        { method: "DELETE" },
      );
      setNotice(removalMessage(result));
      await reload(token);
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "Authorization could not be removed.");
    } finally {
      setRemoving(null);
    }
  };

  return (
    <main className="mx-auto max-w-5xl space-y-8 p-6 text-slate-900 md:p-10">
      <header className="border-b border-slate-200 pb-6">
        <p className="text-sm font-semibold uppercase tracking-wider text-indigo-700">
          OAuth Manager
        </p>
        <h1 className="mt-2 text-3xl font-bold">Authorizations</h1>
        <p className="mt-2 text-slate-600">
          Manage OAuth connections granted to Deploy Commander managers.
        </p>
        <p className="mt-4 break-all rounded-lg bg-slate-50 p-3 text-sm">
          <span className="font-semibold">Public callback base URL: </span>
          <code>{callbackBaseURL || "Loading…"}</code>
        </p>
        <p className="mt-2 text-xs text-slate-500">Signed in manager: {managerId}</p>
      </header>
      {error && (
        <div
          role="alert"
          className="rounded-lg border border-red-200 bg-red-50 p-4 text-sm text-red-800"
        >
          {error}
        </div>
      )}
      {notice && (
        <div
          role="status"
          className="rounded-lg border border-emerald-200 bg-emerald-50 p-4 text-sm text-emerald-800"
        >
          {notice}
        </div>
      )}
      <section aria-labelledby="auth-list-heading">
        <div className="mb-4 flex items-center justify-between gap-3">
          <h2 id="auth-list-heading" className="text-xl font-semibold">
            Stored authorizations
          </h2>
          <button
            type="button"
            onClick={() => void reload(token)}
            className="rounded-md border border-slate-300 px-3 py-2 text-sm font-medium hover:bg-slate-50"
          >
            Refresh list
          </button>
        </div>
        {loading ? (
          <p className="text-slate-600">Loading authorizations…</p>
        ) : items.length === 0 ? (
          <p className="rounded-lg border border-dashed border-slate-300 p-8 text-center text-slate-600">
            No OAuth authorizations are stored for your account.
          </p>
        ) : (
          <ul className="space-y-4">
            {items.map((item) => (
              <li
                key={item.authorization_id}
                className="rounded-xl border border-slate-200 bg-white p-5 shadow-sm"
              >
                <div className="flex flex-col justify-between gap-4 sm:flex-row">
                  <div className="min-w-0 space-y-3">
                    <div className="flex flex-wrap items-center gap-3">
                      <h3 className="text-lg font-semibold">{item.token_name}</h3>
                      <StatusPill status={item.status} />
                    </div>
                    <dl className="grid gap-x-8 gap-y-3 text-sm sm:grid-cols-2">
                      <Info label="Calling manager" value={item.calling_manager_id} />
                      <Info label="Expiration" value={formatDate(item.expires_at)} />
                      <Info
                        label="Automatic refresh"
                        value={item.automatic_refresh ? "Enabled" : "Disabled"}
                      />
                      <Info label="Last refresh" value={formatDate(item.last_refresh_at)} />
                      <Info
                        label="Last refresh error"
                        value={
                          item.last_refresh_error
                            ? (ERROR_LABELS[item.last_refresh_error] ?? "Refresh failed")
                            : "None"
                        }
                      />
                      <Info
                        label="Granted scopes"
                        value={item.granted_scopes.length ? item.granted_scopes.join(", ") : "None"}
                      />
                    </dl>
                    <p className="break-all text-xs text-slate-500">
                      <span className="font-medium">Provider callback URL: </span>
                      <code>{item.callback_url}</code>
                    </p>
                  </div>
                  <button
                    type="button"
                    disabled={removing === item.authorization_id}
                    onClick={() => void remove(item)}
                    className="h-fit shrink-0 rounded-lg border border-red-300 px-4 py-2 font-medium text-red-700 hover:bg-red-50 disabled:opacity-50"
                  >
                    {removing === item.authorization_id ? "Removing…" : "Remove"}
                  </button>
                </div>
              </li>
            ))}
          </ul>
        )}
      </section>
    </main>
  );
}

function isAuthorizationFlow(value: unknown): value is {
  purpose: "oauth-authorization";
  authorization_id: string;
  authorization_url: string;
  expires_at: string;
} {
  if (!value || typeof value !== "object") return false;
  const metadata = value as Record<string, unknown>;
  return (
    metadata.purpose === "oauth-authorization" &&
    typeof metadata.authorization_id === "string" &&
    /^[0-9a-f]{8}-[0-9a-f]{4}-[1-8][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/i.test(
      metadata.authorization_id,
    ) &&
    typeof metadata.authorization_url === "string" &&
    typeof metadata.expires_at === "string" &&
    Number.isFinite(Date.parse(metadata.expires_at))
  );
}

function StatusPill({ status }: { status: AuthorizationStatus["status"] }) {
  const style =
    status === "authorized"
      ? "bg-emerald-100 text-emerald-800"
      : status === "expired"
        ? "bg-amber-100 text-amber-800"
        : "bg-red-100 text-red-800";
  return (
    <span className={`rounded-full px-2.5 py-1 text-xs font-semibold capitalize ${style}`}>
      {status.replaceAll("_", " ")}
    </span>
  );
}
function Info({ label, value }: { label: string; value: string }) {
  return (
    <div>
      <dt className="text-xs font-semibold uppercase tracking-wide text-slate-500">{label}</dt>
      <dd className="mt-1 break-words">{value}</dd>
    </div>
  );
}
function formatDate(value: string | null): string {
  return value ? new Date(value).toLocaleString() : "Not available";
}
function removalMessage(result: RemovalResult): string {
  const revocation =
    result.revocation === "revoked"
      ? "Provider revocation confirmed."
      : result.revocation === "unsupported"
        ? "The provider does not support revocation."
        : result.revocation === "unavailable"
          ? "Provider revocation could not be confirmed."
          : "No provider revocation was needed.";
  return `Local authorization removed. ${revocation}`;
}
