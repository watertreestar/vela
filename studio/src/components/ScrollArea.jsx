import { useEffect, useRef } from "react";

export function ScrollArea({ children, resetKey, label }) {
  const viewport = useRef(null);

  useEffect(() => {
    viewport.current.scrollTop = 0;
  }, [resetKey]);

  return <div className="vela-scroll-area">
    <div ref={viewport} className="vela-scroll-viewport" role="region" aria-label={label} tabIndex={0}>
      <div className="vela-scroll-content">{children}</div>
    </div>
  </div>;
}
