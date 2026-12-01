declare module "bun:test" {
  export function describe(name: string, fn: () => void): void;
  export function test(name: string, fn: () => void | Promise<void>): void;
  export function beforeEach(fn: () => void | Promise<void>): void;
  export function afterEach(fn: () => void | Promise<void>): void;
  export interface Expectation {
    toBe(expected: unknown): void;
    toEqual(expected: unknown): void;
    toContain(expected: unknown): void;
    toHaveLength(length: number): void;
    toBeDefined(): void;
    toBeNull(): void;
    toThrow(expected?: string | RegExp): void;
    rejects: {
      toThrow(expected?: string | RegExp): Promise<void>;
    };
  }
  export function expect(actual: unknown): Expectation;
}

declare namespace Bun {
  class CryptoHasher {
    constructor(algorithm: string);
    update(data: string | Uint8Array | Buffer): this;
    digest(encoding: "hex" | "base64"): string;
  }
}
