import { Component } from "react";
import type { ReactNode } from "react";
import { Button } from "./ui";

// App-root boundary (structure review FS9): a render crash anywhere below here shows one plain
// sentence and a Reload instead of a blank page. WidgetBoundary keeps section-level crashes
// inside their card; this one is the net under the whole app.
export class AppBoundary extends Component<{ children: ReactNode }, { failed: boolean }> {
  state = { failed: false };
  static getDerivedStateFromError() {
    return { failed: true };
  }
  componentDidCatch(error: unknown) {
    console.error("app render failed", error);
  }
  render() {
    if (!this.state.failed) return this.props.children;
    return (
      <div className="auth-screen" role="alert">
        <div className="auth-card">
          <h1>OpenManage</h1>
          <p>Something went wrong on this page.</p>
          <Button variant="primary" onClick={() => window.location.reload()}>
            Reload
          </Button>
        </div>
      </div>
    );
  }
}
