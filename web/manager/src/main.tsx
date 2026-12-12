import React from "react";
import { createRoot } from "react-dom/client";
import "./style.css";

function Manager() {
  return (
    <main className="mx-auto max-w-4xl p-8">
      <h1 className="text-2xl font-semibold">OAuth authorizations</h1>
      <p className="mt-3 text-slate-600">Open this manager inside Deploy Commander.</p>
    </main>
  );
}

createRoot(document.getElementById("root")!).render(
  <React.StrictMode>
    <Manager />
  </React.StrictMode>,
);
