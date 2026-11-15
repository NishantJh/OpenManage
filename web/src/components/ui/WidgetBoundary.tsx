import { Component } from "react";
import type { ReactNode } from "react";

export class WidgetBoundary extends Component<
  { name: string; children: ReactNode },
  { failed: boolean }
> {
  state = { failed: false };
  static getDerivedStateFromError() {
    return { failed: true };
  }
  componentDidCatch(error: unknown) {
    console.error(this.props.name, error);
  }
  render() {
    if (!this.state.failed) return this.props.children;
    return (
      <div className="ui-card-body" role="alert">
        <p>{this.props.name} could not load.</p>
        <button
          type="button"
          className="ui-btn ui-btn-secondary"
          onClick={() => this.setState({ failed: false })}
        >
          Retry
        </button>
      </div>
    );
  }
}
