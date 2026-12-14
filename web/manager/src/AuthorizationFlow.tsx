import { useEffect, useRef, useState } from "react";
import type { Wire } from "@ezenki/deploy-commander-installer-interface";
import { api, getAuthorizationAttempt } from "./api";

type Attempt = {
  purpose: "oauth-authorization";
  authorization_id: string;
  authorization_url: string;
  expires_at: string;
};

export function AuthorizationFlow({
  wire,
  managerId,
  callingManagerId,
  token,
  attempt,
}: {
  wire: Wire;
  managerId: string;
  callingManagerId: string;
  token: string;
  attempt: Attempt;
}) {
  const popup = useRef<Window | null>(null);
  const closed = useRef(false);
  const failedChecks = useRef(0);
  const [callbackBaseURL, setCallbackBaseURL] = useState("");
  const [status, setStatus] = useState("Checking authorization…");
  const [error, setError] = useState("");

  useEffect(() => {
    const controller = new AbortController();
    let timer: ReturnType<typeof setTimeout> | undefined;
    async function check() {
      if (Date.now() >= new Date(attempt.expires_at).getTime()) {
        finish("expired");
        return;
      }
      try {
        const config = await api<{ callback_base_url: string }>(token, "/api/v1/oauth/config", {
          signal: controller.signal,
        });
        if (!isValidLaunch(attempt, config.callback_base_url)) {
          throw new Error("Authorization link does not match the approved Corvo callback.");
        }
        setCallbackBaseURL(config.callback_base_url);
        const current = await getAuthorizationAttempt(
          token,
          attempt.authorization_id,
          callingManagerId,
          controller.signal,
        );
        if (current.authorization_id !== attempt.authorization_id) {
          throw new Error("Authorization attempt did not match the requested attempt.");
        }
        failedChecks.current = 0;
        if (current.status === "pending") {
          if (Date.now() >= new Date(current.expires_at).getTime()) {
            finish("expired");
            return;
          }
          timer = setTimeout(() => void check(), 2000);
          return;
        }
        finish(current.status);
      } catch (cause) {
        if (controller.signal.aborted) return;
        failedChecks.current += 1;
        setError(
          cause instanceof Error ? cause.message : "Authorization status could not be checked.",
        );
        if (failedChecks.current >= 5) {
          closed.current = true;
          wire.close({
            manager: managerId,
            ok: false,
            error: { message: "Authorization status could not be confirmed." },
          });
          return;
        }
        timer = setTimeout(() => void check(), 5000);
      }
    }
    function finish(result: string) {
      setStatus(statusMessage(result));
      if (closed.current) return;
      closed.current = true;
      try {
        popup.current?.close();
      } catch {
        // A provider can detach the window from the popup handle.
      }
      wire.close({
        manager: managerId,
        ok: true,
        result: { authorization_id: attempt.authorization_id, status: result },
      });
    }
    void check();
    return () => {
      controller.abort();
      if (timer) clearTimeout(timer);
      try {
        popup.current?.close();
      } catch {
        // The browser may no longer expose the opened window.
      }
    };
  }, [attempt, callingManagerId, managerId, token, wire]);

  const launch = () => {
    if (!isValidLaunch(attempt, callbackBaseURL)) return;
    const child = window.open("", "_blank");
    if (!child) {
      setError("The browser blocked the authorization window. Allow popups, then try again.");
      return;
    }
    popup.current = child;
    child.opener = null;
    child.location.replace(attempt.authorization_url);
    setError("");
  };

  return (
    <main className="mx-auto max-w-xl space-y-4 p-8 text-slate-900">
      <h1 className="text-2xl font-bold">Connect provider account</h1>
      <p role="status">{status}</p>
      {error && (
        <p role="alert" className="text-red-700">
          {error}
        </p>
      )}
      {callbackBaseURL && Date.now() < new Date(attempt.expires_at).getTime() && (
        <button
          type="button"
          onClick={launch}
          className="rounded-lg bg-indigo-700 px-5 py-2.5 font-semibold text-white hover:bg-indigo-800"
        >
          Continue to provider
        </button>
      )}
    </main>
  );
}

function isValidLaunch(attempt: Attempt, callbackBaseURL: string): boolean {
  try {
    const callback = new URL(callbackBaseURL);
    const launch = new URL(attempt.authorization_url);
    const prefix = `${callback.pathname}/start/`;
    const launchToken = launch.pathname.startsWith(prefix)
      ? launch.pathname.slice(prefix.length)
      : "";
    return (
      callback.protocol === "https:" &&
      callback.username === "" &&
      callback.password === "" &&
      callback.search === "" &&
      callback.hash === "" &&
      launch.origin === callback.origin &&
      launch.username === "" &&
      launch.password === "" &&
      launch.search === "" &&
      launch.hash === "" &&
      /^[A-Za-z0-9_-]{43}$/.test(launchToken)
    );
  } catch {
    return false;
  }
}

function statusMessage(status: string): string {
  switch (status) {
    case "succeeded":
      return "Provider authorization completed.";
    case "denied":
      return "Provider authorization was denied.";
    case "failed":
      return "Provider authorization could not be completed.";
    case "cancelled":
      return "Provider authorization was cancelled.";
    case "superseded":
      return "This authorization attempt was replaced by a newer attempt.";
    default:
      return "Provider authorization expired.";
  }
}
