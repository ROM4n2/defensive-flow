import React from "react";
import { workbenchApi } from "../api";

interface ErrorBoundaryState {
  hasError: boolean;
  message: string;
}

export class ErrorBoundary extends React.Component<
  { children: React.ReactNode },
  ErrorBoundaryState
> {
  state: ErrorBoundaryState = { hasError: false, message: "" };

  static getDerivedStateFromError(error: Error): ErrorBoundaryState {
    return {
      hasError: true,
      message: error?.message || "界面渲染出现未预期错误"
    };
  }

  componentDidCatch(error: Error, info: React.ErrorInfo): void {
    void workbenchApi.recordClientLog({
      source: "frontend",
      level: "error",
      op: "react.error_boundary",
      ok: false,
      code: "render_error",
      message: error?.message || "React render error",
      detail: `${error?.stack || ""}\n${info?.componentStack || ""}`.trim()
    });
  }

  render() {
    if (!this.state.hasError) {
      return this.props.children;
    }
    return (
      <div
        style={{
          height: "100vh",
          display: "flex",
          flexDirection: "column",
          alignItems: "center",
          justifyContent: "center",
          gap: 12,
          padding: 32,
          background: "#f8fafb",
          color: "#1f2933",
          textAlign: "center"
        }}
      >
        <h2 style={{ margin: 0, fontSize: 18 }}>界面遇到渲染异常</h2>
        <p style={{ margin: 0, maxWidth: 560, fontSize: 13, color: "#52606d" }}>
          {this.state.message}
        </p>
        <p style={{ margin: 0, fontSize: 12, color: "#7b8794" }}>
          错误堆栈已写入诊断日志，可点击下方按钮恢复界面。
        </p>
        <button
          type="button"
          className="btn primary"
          onClick={() => window.location.reload()}
        >
          重新加载界面
        </button>
      </div>
    );
  }
}
