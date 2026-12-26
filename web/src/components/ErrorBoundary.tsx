import { Component, type ErrorInfo, type ReactNode } from 'react';

interface ErrorBoundaryState {
  error: Error | null;
}

export class ErrorBoundary extends Component<{ children: ReactNode }, ErrorBoundaryState> {
  state: ErrorBoundaryState = { error: null };

  static getDerivedStateFromError(error: Error): ErrorBoundaryState {
    return { error };
  }

  componentDidCatch(error: Error, info: ErrorInfo) {
    console.error('Kino ErrorBoundary caught render error:', error, info.componentStack);
  }

  private handleGoHome = () => {
    if (typeof window !== 'undefined') {
      window.location.hash = '#/';
    }
    this.setState({ error: null });
  };

  private handleReload = () => {
    if (typeof window !== 'undefined') {
      window.location.reload();
    }
  };

  render() {
    const { error } = this.state;
    if (!error) return this.props.children;

    return (
      <div
        style={{
          minHeight: '100vh',
          background: 'var(--k-bg, #0a0c11)',
          color: 'var(--k-text, #f4f2ec)',
          display: 'flex',
          alignItems: 'center',
          justifyContent: 'center',
          padding: 24,
        }}
      >
        <div
          style={{
            width: '100%',
            maxWidth: 520,
            padding: '32px 28px',
            borderRadius: 'var(--k-radius-xl, 22px)',
            background: 'var(--k-surface, #12151e)',
            border: '1px solid var(--k-hairline-strong, rgba(255,255,255,0.14))',
            display: 'flex',
            flexDirection: 'column',
            gap: 16,
          }}
        >
          <span
            style={{
              fontSize: 11.5,
              letterSpacing: '0.18em',
              textTransform: 'uppercase',
              color: 'var(--k-gold, #d9b56c)',
            }}
          >
            Kino · Recovery
          </span>
          <h1 className="k-serif" style={{ fontSize: 26, fontWeight: 600 }}>
            页面渲染遇到意外中断
          </h1>
          <p style={{ fontSize: 13.5, color: 'var(--k-text-2, rgba(244,242,236,0.72))', lineHeight: 1.65 }}>
            当前视图发生未捕获异常，本地片库与播放进度均未受损。可以返回放映厅首页或刷新页面继续使用。
          </p>
          <div
            className="k-mono"
            style={{
              padding: '10px 12px',
              borderRadius: 10,
              background: 'var(--k-bg, #0a0c11)',
              border: '1px solid var(--k-hairline, rgba(255,255,255,0.08))',
              fontSize: 12,
              color: 'var(--k-danger-text, #f0958e)',
              wordBreak: 'break-word',
              maxHeight: 120,
              overflowY: 'auto',
            }}
          >
            {error.message || 'Unknown render error'}
          </div>
          <div style={{ display: 'flex', gap: 10, justifyContent: 'flex-end', flexWrap: 'wrap', marginTop: 4 }}>
            <button type="button" className="k-btn-glass" onClick={this.handleGoHome}>
              返回放映厅
            </button>
            <button type="button" className="k-btn-ivory" onClick={this.handleReload}>
              重新加载
            </button>
          </div>
        </div>
      </div>
    );
  }
}
