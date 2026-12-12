import React from "react";
import { createRoot } from "react-dom/client";
import "./style.css";

function Installer() {
  return (
    <main className="mx-auto max-w-2xl p-8">
      <h1 className="text-2xl font-semibold">Set up OAuth Manager</h1>
      <p className="mt-3 text-slate-600">
        Connect Deploy Commander and approve a public callback route through Corvo.
      </p>
    </main>
  );
}

createRoot(document.getElementById("root")!).render(
  <React.StrictMode>
    <Installer />
  </React.StrictMode>,
);
