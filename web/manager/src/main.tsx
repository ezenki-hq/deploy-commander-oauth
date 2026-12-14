import React from "react";
import { createRoot } from "react-dom/client";
import {
  createWire,
  RPC,
  Caller,
  type RPCCall,
  type RPCResponse,
} from "@ezenki/deploy-commander-installer-interface";
import "./style.css";
import { App } from "./App";

async function start() {
  const wire = createWire(
    async (call: RPCCall): Promise<RPCResponse> => ({
      ok: false,
      error: { message: `Unsupported interface request: ${call.request}` },
    }),
  );
  try {
    const caller = RPC.SetupRPCCaller(wire);
    const managerId = await caller.getManager();
    const callingManager = await caller.getCallingManager();
    const metadata = await caller.getMetadata();
    const tokenManager = await Caller.generateTokenManager(caller);
    createRoot(document.getElementById("root")!).render(
      <App
        wire={wire}
        managerId={managerId}
        tokenManager={tokenManager}
        callingManager={callingManager}
        metadata={metadata}
      />,
    );
  } catch {
    wire.end();
    createRoot(document.getElementById("root")!).render(
      <main className="mx-auto max-w-3xl p-8">
        Open OAuth Manager inside Deploy Commander to manage authorizations.
      </main>,
    );
  }
}
if (window.parent === window) {
  createRoot(document.getElementById("root")!).render(
    <main className="mx-auto max-w-3xl p-8">
      Open OAuth Manager inside Deploy Commander to manage authorizations.
    </main>,
  );
} else {
  void start();
}
