export interface EngineSpec {
  name: string;
  path: string;
  args: string[];
  threads: number | null;
  enabled: boolean;
}
export interface Engine {
  spec: EngineSpec;
  found: boolean;
  status: {
    State: string;
    Message: string;
    Since: string;
    Hello: Record<string, unknown> | null;
    PID: number;
    Starts: number;
  };
  log: string[];
}
export interface Job {
  id: string;
  engine: string;
  state: string;
  created_at: string;
  progress: { percent?: number; phase?: string };
  error?: { code: string; message: string };
}
export interface Snapshot {
  version: string;
  edition: 'community';
  active: number;
  connection: { api_host: string; api_port: number };
  engines: Engine[];
  jobs: Job[];
}
export type Submit = (event: SubmitEvent) => Promise<void>;

export interface EngineCandidate {
  path: string;
  filename_version: string;
  version: string | null;
  state: string;
  message: string;
  engine: string;
  title: string;
  build_revision: string;
}
export interface ConfiguredEngine {
  name: string;
  group: string;
  path: string;
  resolved_path: string;
  available: boolean;
  message: string;
}
export interface EngineInventory {
  groups: { id: string; title: string; candidates: EngineCandidate[] }[];
  configured: ConfiguredEngine[];
  warnings: string[];
}
