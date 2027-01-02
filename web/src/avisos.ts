// Lo que avisa el programa (avisos, en API_LOCAL.md) llega en español y con su código. En inglés se dice por el código, y los datos que lleva dentro (los
// gigas, una versión, una cartera) se sacan de su propia frase.
import { idioma } from "./idioma.ts";

const EN: Record<string, (dice: string) => string> = {
  poca_memoria: (dice) => `This computer has ${(/[\d,.]+ GB/.exec(dice)?.[0] ?? "little").replace(",", ".")} of memory. It may be slow with other programs open.`,
  nodo: (dice) => (/reloj|hora/.test(dice) ? "The clock of this computer seems to be wrong. Set it right: otherwise the network does not let it in."
    : "In the last turns there was no time to finish any task. Close other programs. If it stays the same, this computer is too slow to help."),
  uso_desconocido: () => "On this system I cannot tell whether you are using the computer. I always work slowly so as not to bother you.",
  cartera: () => "I cannot open your purse.",
  cartera_cambiada: (dice) => {
    const [antes, ahora] = dice.match(/0x[0-9a-fA-F]+…[0-9a-fA-F]+/g) ?? [];
    return `The purse of this computer has changed${antes && ahora ? `: it was ${antes} and now it is ${ahora}` : ""}. Was it not you? Keep the previous 12 words safe: they bring the other one back. This notice goes away when you write down the new ones.`;
  },
  version_antigua: (dice) => `Whoever made this program warns you: the network may stop paying for what is done with versions older than ${/\d+\.\d+\.\d+/.exec(dice)?.[0] ?? "the next one"}. You decide when to update it.`,
  sin_icono: () => "This computer has no icon next to the clock. To come back here, open the program again. To close it completely, use the button on this page.",
};

/** En el idioma de la página. De uno que no se conozca, sus palabras. */
export const deAviso = (a: { codigo: string; texto: string }): string =>
  idioma === "en" && Object.prototype.hasOwnProperty.call(EN, a.codigo) ? EN[a.codigo]!(a.texto) : a.texto;
