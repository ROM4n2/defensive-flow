import React from "react";
import ReactDOM from "react-dom/client";
import App from "./App";
import { workbenchApi } from "./api";
import { ErrorBoundary } from "./components/ErrorBoundary";
import "./styles.css";
import "./river.css";

window.addEventListener("error", (ev) => {
  void workbenchApi.recordClientLog({
    source: "frontend",
    level: "error",
    op: "window.error",
    ok: false,
    code: "uncaught_error",
    message: ev.message || "Unhandled window error",
    detail: ev.error instanceof Error ? ev.error.stack || ev.error.message : `${ev.filename}:${ev.lineno}:${ev.colno}`
  });
});

window.addEventListener("unhandledrejection", (ev) => {
  const reason = ev.reason;
  const message = reason instanceof Error ? reason.message : String(reason ?? "Unhandled promise rejection");
  const detail = reason instanceof Error ? reason.stack || reason.message : "";
  void workbenchApi.recordClientLog({
    source: "frontend",
    level: "error",
    op: "window.unhandledrejection",
    ok: false,
    code: "unhandled_rejection",
    message,
    detail
  });
});

ReactDOM.createRoot(document.getElementById("root")!).render(
  <React.StrictMode>
    <ErrorBoundary>
      <App />
    </ErrorBoundary>
  </React.StrictMode>
);
