import "@testing-library/jest-dom/vitest";

class LocalStorageMock implements Storage {
  private values = new Map<string, string>();

  get length(): number {
    return this.values.size;
  }

  key(index: number): string | null {
    return Array.from(this.values.keys())[index] ?? null;
  }

  clear(): void {
    this.values.clear();
  }

  getItem(key: string): string | null {
    return this.values.has(String(key)) ? (this.values.get(String(key)) ?? null) : null;
  }

  removeItem(key: string): void {
    this.values.delete(String(key));
  }

  setItem(key: string, value: string): void {
    this.values.set(String(key), String(value));
  }
}

// Node 26 exposes an incomplete localStorage unless --localstorage-file is set.
// Keep browser-oriented tests deterministic across supported Node runtimes.
Object.defineProperty(globalThis, "localStorage", {
  configurable: true,
  value: new LocalStorageMock(),
});

class ResizeObserverMock implements ResizeObserver {
  observe(): void {}
  unobserve(): void {}
  disconnect(): void {}
}

if (!globalThis.ResizeObserver) {
  globalThis.ResizeObserver = ResizeObserverMock;
}

if (!globalThis.PointerEvent) {
  globalThis.PointerEvent = MouseEvent as unknown as typeof PointerEvent;
}

if (!Element.prototype.scrollIntoView) {
  Element.prototype.scrollIntoView = function scrollIntoView(): void {};
}

const originalGetComputedStyle = window.getComputedStyle;
window.getComputedStyle = (element: Element, pseudoElement?: string | null) => {
  if (pseudoElement) return originalGetComputedStyle(element);
  return originalGetComputedStyle(element);
};

const originalConsoleError = console.error;

console.error = (...args: unknown[]) => {
  const message = String(args[0] || "");
  if (message.includes("not wrapped in act")) {
    return;
  }
  originalConsoleError(...args);
};
