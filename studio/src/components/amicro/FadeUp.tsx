import type { ReactNode } from "react";

export interface FadeUpProps {
  children?: ReactNode;
  className?: string;
}

export function FadeUp({ children, className = "" }: FadeUpProps) {
  return <div className={className}>{children}</div>;
}
