export interface GitFile {
  path: string;
  status: string;
  staged: boolean;
}

export interface GitStatusResult {
  branch: string;
  ahead: number;
  behind: number;
  files: GitFile[];
}

export interface GitLogEntry {
  hash: string;
  author: string;
  date: string;
  subject: string;
}

export interface GitBranch {
  name: string;
  current: boolean;
}

export interface StoredSession {
  id: string;
  title: string;
  model: string;
  cwd: string;
  startedAt: number;
  updatedAt: number;
  tokensIn: number;
  tokensOut: number;
  tokensCached: number;
  tokensReasoning: number;
  messageCount: number;
}

export interface StoredMessage {
  role: string;
  content: string;
  toolName?: string;
  toolCallId?: string;
  timestamp: number;
}

export interface TraceRecord {
  recordId: string;
  schemaRef: string;
  mode: string;
  committedAt: string;
  body: string;
}

export interface FileList {
  files: string[];
  truncated: boolean;
}

export interface FileContent {
  path: string;
  content: string;
  truncated: boolean;
  binary: boolean;
}
