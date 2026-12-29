// Lo único que usamos y no entienden los navegadores de 2021: [].at(). Va lo primero.
if (!Array.prototype.at) {
  Object.defineProperty(Array.prototype, "at", {
    configurable: true,
    writable: true,
    value(this: unknown[], n: number) {
      return this[n < 0 ? this.length + n : n];
    },
  });
}

export {};
