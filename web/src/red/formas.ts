// Lo que cuenta un servidor lo escribe otra persona y puede ser cualquier cosa. Aquí se dice qué forma tiene que tener: lo que no la tenga se quita al
// llegar, antes de que nadie lo use. Un dato de otro tipo (una lista donde va un texto) dejaba la página colgada.

/** Devuelve lo mismo, o undefined si no vale. null pasa: a veces quiere decir algo. */
export type Forma = (x: unknown) => unknown;

export const texto: Forma = (x) => (typeof x === "string" || x === null ? x : undefined);
export const numero: Forma = (x) => (Number.isFinite(x) || x === null ? x : undefined);
export const siONo: Forma = (x) => (typeof x === "boolean" || x === null ? x : undefined);
export const lista = (de: Forma, tope: number): Forma => (x) => (Array.isArray(x) ? x.slice(0, tope).map(de).filter((y) => y !== undefined && y !== null) : undefined);
/** Un objeto con esos campos. Los que no se nombran pasan como vengan. */
export const objeto = (campos: Record<string, Forma>): Forma => (x) =>
  typeof x === "object" && x !== null && !Array.isArray(x) ? { ...x, ...Object.fromEntries(Object.entries(campos).map(([k, f]) => [k, f((x as Record<string, unknown>)[k])])) } : undefined;
