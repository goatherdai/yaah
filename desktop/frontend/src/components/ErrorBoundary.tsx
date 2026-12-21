import { Component, type ErrorInfo, type ReactNode } from "react";

interface ErrorBoundaryState {
  error: Error | null;
}

/**
 * Last-resort guard: a render error in a panel or the transcript shows a
 * recoverable message instead of blanking the shell.
 */
export class ErrorBoundary extends Component<{ children: ReactNode }, ErrorBoundaryState> {
  state: ErrorBoundaryState = { error: null };

  static getDerivedStateFromError(error: Error): ErrorBoundaryState {
    return { error };
  }

  componentDidCatch(error: Error, info: ErrorInfo) {
    console.error("yaah desktop render error", error, info.componentStack);
  }

  private reset = () => this.setState({ error: null });

  render() {
    const { error } = this.state;
    if (!error) return this.props.children;
    return (
      <div className="flex h-screen items-center justify-center bg-canvas p-6 text-surround-fg">
        <div role="alert" className="w-full max-w-lg rounded-xl border border-rose-500/30 bg-rose-500/10 p-5">
          <h1 className="text-sm font-semibold text-status-danger">The interface hit an error</h1>
          <p className="mt-2 font-mono text-xs leading-5 text-status-danger">{error.message}</p>
          <button
            className="mt-4 rounded-md border border-slate-700 bg-slate-900 px-3 py-1.5 text-xs text-slate-200"
            onClick={this.reset}
          >
            Try again
          </button>
        </div>
      </div>
    );
  }
}
