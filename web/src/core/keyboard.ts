// Global Web Keyboard Policy + Layered Escape Stack (per AGENTS.md)

type EscapeHandler = () => void;
const escapeStack: EscapeHandler[] = [];

export function pushEscapeHandler(handler: EscapeHandler): () => void {
  escapeStack.push(handler);
  return () => {
    const idx = escapeStack.lastIndexOf(handler);
    if (idx >= 0) escapeStack.splice(idx, 1);
  };
}

export function installGlobalKeyboardPolicy(onOpenCommandPalette: () => void): () => void {
  const onKeyDown = (e: KeyboardEvent) => {
    // Default intercept plain Tab / Shift+Tab focus cycling across all views & dialogs
    if (e.key === 'Tab' && !e.ctrlKey && !e.metaKey && !e.altKey && !e.isComposing) {
      e.preventDefault();
      return;
    }

    // Escape closes topmost active layer first (popover -> inspector -> dialog)
    if (e.key === 'Escape' && !e.isComposing) {
      const top = escapeStack[escapeStack.length - 1];
      if (top) {
        e.preventDefault();
        top();
      }
      return;
    }

    // Global Command Search: / or Cmd/Ctrl + K
    const tag = (document.activeElement as HTMLElement | null)?.tagName;
    const isTyping = tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT' || (document.activeElement as HTMLElement | null)?.isContentEditable;

    if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
      e.preventDefault();
      onOpenCommandPalette();
      return;
    }
    if (e.key === '/' && !isTyping && !e.ctrlKey && !e.metaKey && !e.altKey && escapeStack.length === 0) {
      e.preventDefault();
      onOpenCommandPalette();
    }
  };

  window.addEventListener('keydown', onKeyDown, true);
  return () => window.removeEventListener('keydown', onKeyDown, true);
}
