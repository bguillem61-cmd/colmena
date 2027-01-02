// Por qué un ordenador no puede enseñar. Lo escribe el programa en español (interno/ensenar/puede.go) y es lo que verá casi todo el mundo, porque pocos tienen la
// tarjeta que hace falta: por eso la página lo sabe decir en inglés. Una prueba lee las del programa y mira que no falte ninguna.

/** La frase del programa y la misma en inglés. Lo que cambia va en %d o %s, en el mismo orden en las dos. */
export const MOTIVOS: readonly (readonly [string, string])[] = [
  ["Enseñar todavía es solo para ordenadores con Linux y una tarjeta gráfica de NVIDIA.",
    "For now, teaching is only for computers with Linux and an NVIDIA graphics card."],
  ["Enseñar todavía es solo para ordenadores con procesador Intel o AMD de 64 bits y una tarjeta gráfica de NVIDIA.",
    "For now, teaching is only for computers with a 64-bit Intel or AMD processor and an NVIDIA graphics card."],
  ["No encuentro ninguna tarjeta gráfica de NVIDIA con su controlador en marcha: hace falta una de %d GB.",
    "I cannot find an NVIDIA graphics card with its driver running: it takes one with %d GB."],
  ["Tu tarjeta (%s) tiene %d GB y para enseñar hace falta una de %d.",
    "Your card (%s) has %d GB, and teaching takes one with %d."],
  ["Tu tarjeta (%s) tiene %d GB y hacen falta 12 o más.",
    "Your card (%s) has %d GB, and it takes 12 or more."],
  ["El controlador de tu tarjeta es el %d y hace falta el %d o uno más nuevo: actualízalo y vuelve a probar.",
    "Your card has driver %d, and it takes %d or a newer one: update it and try again."],
  ["Este ordenador tiene %s de memoria y hacen falta %d GB.",
    "This computer has %s of memory, and it takes %d GB."],
  ["Con una tarjeta de %d GB hacen falta 60 GB de memoria, y este ordenador tiene %s. Con una tarjeta de 24 GB bastan 32.",
    "With a %d GB card it takes 60 GB of memory, and this computer has %s. With a 24 GB card, 32 are enough."],
  ["Hacen falta %s libres en el disco y quedan %s.",
    "It takes %s free on the disk, and there are %s left."],
];

/** La misma frase en inglés. Si no es de las que conoce, porque el programa es de otra versión, la deja como está: mejor en español que nada. */
export function motivoEnIngles(x: string): string {
  for (const [es, en] of MOTIVOS) {
    const trozos = es.split(/%[ds]/).map((y) => y.replace(/[.*+?^${}()|[\]\\]/g, "\\$&"));
    const m = new RegExp(`^${trozos.join("(.+?)")}$`).exec(x);
    let i = 0;
    if (m) return en.replace(/%[ds]/g, () => m[++i] ?? "");
  }
  return x;
}
