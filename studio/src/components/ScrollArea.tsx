import { useEffect, useRef, type ReactNode } from "react";

export interface ScrollAreaProps {
  children?: ReactNode;
  resetKey?: unknown;
  label?: string;
}

export function ScrollArea({ children, resetKey, label }: ScrollAreaProps) {
  const viewport = useRef<HTMLDivElement | null>(null);

  useEffect(() => {
    if (viewport.current) {
      viewport.current.scrollTop = 0;
    }
  }, [resetKey]);

  return (
    <div className="vela-scroll-area">
      <div ref={viewport} className="vela-scroll-viewport" role="region" aria-label={label} tabIndex={0}>
        <div className="vela-scroll-content">{children}</div>
      </div>
    </div>
  );
}
