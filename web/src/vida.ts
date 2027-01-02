// Lo que se mueve en la página, siempre una vez y al llegar a ello. Con «menos movimiento», o en un navegador que no sabe avisar de lo que se
// ve, todo sale ya puesto.
import { numero } from "./idioma.ts";

/** No hay que mover nada: todo sale ya en su sitio. */
export const quieto = (): boolean => matchMedia("(prefers-reduced-motion: reduce)").matches || typeof IntersectionObserver === "undefined";

/** Llama una vez cuando se ve esa parte de la pantalla. margen: cuánto hay que pasar del borde de abajo, en tanto por ciento. */
export function alLlegar(e: Element, que: () => void, margen = 12): void {
  if (quieto()) return que();
  const o = new IntersectionObserver((l) => {
    if (!l.some((x) => x.isIntersecting)) return;
    o.disconnect();
    que();
  }, { rootMargin: `0px 0px -${margen}% 0px` });
  o.observe(e);
}

/** Aparece al llegar. Lo que pone se puede leer desde el principio con un lector de pantalla: solo cambia cómo se ve. */
export function aparece<T extends HTMLElement>(e: T, margen = 12): T {
  e.classList.add("aparece");
  alLlegar(e, () => e.classList.add("visto"), margen);
  return e;
}

/** Una cifra que sube hasta su valor al llegar a ella. El lector de pantalla lee el valor de verdad, que va escrito aparte. */
export function sube(e: HTMLElement, hasta: number, desde = 0, dura = 1400): void {
  e.textContent = numero(hasta);
  if (quieto()) return;
  e.textContent = numero(desde);
  alLlegar(e, () => {
    const t0 = performance.now();
    const paso = (t: number) => {
      const x = Math.min(1, (t - t0) / dura);
      e.textContent = numero(Math.round(desde + (hasta - desde) * (1 - (1 - x) ** 3)));
      if (x < 1) requestAnimationFrame(paso);
    };
    requestAnimationFrame(paso);
  });
}
