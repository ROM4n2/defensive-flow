import { Call, Events } from "@wailsio/runtime";
import type {
  CancelResponse,
  DigestResponse,
  InitRequest,
  LogResponse,
  PathResponse,
  ProgressEvent,
  RepoResponse,
  ReturnRequest,
  RunResponse,
  RunView,
  SpecPreviewResponse,
  StepRequest,
  Task
} from "./types";

const SERVICE = "github.com/ROM4n2/defensive-flow/desktop/bridge.WorkbenchService";

async function invoke<T>(method: string, ...args: unknown[]): Promise<T> {
  return (await Call.ByName(`${SERVICE}.${method}`, ...args)) as T;
}

export const workbenchApi = {
  inspect: (runPath: string) => invoke<RunResponse>("Inspect", runPath),
  inspectRepo: (repo: string) => invoke<RepoResponse>("InspectRepo", repo),
  previewSpecFile: (specPath: string) =>
    invoke<SpecPreviewResponse>("PreviewSpecFile", specPath),
  computeTaskDigest: (task: Task) =>
    invoke<DigestResponse>("ComputeTaskDigest", task),
  init: (req: InitRequest) => invoke<RunResponse>("Init", req),
  confirmTask: (runDir: string, confirmSHA: string) =>
    invoke<RunResponse>("ConfirmTask", runDir, confirmSHA),
  returnTask: (runDir: string, reason: string) =>
    invoke<RunResponse>("ReturnTask", runDir, reason),
  executeStep: (req: StepRequest) => invoke<RunResponse>("ExecuteStep", req),
  cancelStep: (runDir: string) => invoke<CancelResponse>("CancelStep", runDir),
  confirmDelivery: (runDir: string, candidateSHA: string) =>
    invoke<RunResponse>("ConfirmDelivery", runDir, candidateSHA),
  returnCandidate: (req: ReturnRequest) =>
    invoke<RunResponse>("ReturnCandidate", req),
  readEvidenceLog: (
    runDir: string,
    attempt: number,
    stream: "stdout" | "stderr",
    offset: number,
    limit: number
  ) => invoke<LogResponse>("ReadEvidenceLog", runDir, attempt, stream, offset, limit),
  pickDirectory: (title: string) => invoke<PathResponse>("PickDirectory", title),
  pickSpecFile: (title: string) => invoke<PathResponse>("PickSpecFile", title)
};

export function onProgressEvent(handler: (ev: ProgressEvent) => void): () => void {
  return Events.On("workbench:progress", (event) => {
    const payload = Array.isArray(event.data) ? event.data[0] : event.data;
    if (payload && typeof payload === "object") {
      handler(payload as ProgressEvent);
    }
  });
}

export function onUpdatedEvent(handler: (view: RunView) => void): () => void {
  return Events.On("workbench:updated", (event) => {
    const payload = Array.isArray(event.data) ? event.data[0] : event.data;
    if (payload && typeof payload === "object") {
      handler(payload as RunView);
    }
  });
}
