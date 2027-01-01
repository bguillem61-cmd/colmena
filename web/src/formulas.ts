// La IA escribe las cuentas en LaTeX («$$12 / 2 = 6 \text{ huevos}$$»). Aquí se pasan a texto corriente: «12 / 2 = 6 huevos».
// Solo cambia texto por texto: no crea nada en la página. Lo que no entiende lo deja como está.

const SIGNOS: Record<string, string> = {
  times: "×", cdot: "·", div: "÷", pm: "±", mp: "∓", leq: "≤", le: "≤", geq: "≥", ge: "≥", neq: "≠", ne: "≠", approx: "≈", equiv: "≡", sim: "∼",
  to: "→", rightarrow: "→", longrightarrow: "→", Rightarrow: "⇒", implies: "⇒", iff: "⇔", leftarrow: "←", infty: "∞", degree: "°", circ: "°", angle: "∠", therefore: "∴",
  ldots: "…", dots: "…", cdots: "…", sum: "∑", prod: "∏", int: "∫", partial: "∂", in: "∈", notin: "∉", cup: "∪", cap: "∩", subset: "⊂", forall: "∀", exists: "∃",
  alpha: "α", beta: "β", gamma: "γ", delta: "δ", Delta: "Δ", epsilon: "ε", theta: "θ", lambda: "λ", mu: "μ", pi: "π", rho: "ρ", sigma: "σ", Sigma: "Σ", tau: "τ", phi: "φ",
  omega: "ω", Omega: "Ω", quad: " ", qquad: " ", left: "", right: "", big: "", Big: "", bigg: "", Bigg: "", displaystyle: "", limits: "", hline: "",
};
const ARRIBA = "⁰¹²³⁴⁵⁶⁷⁸⁹";
const ABAJO = "₀₁₂₃₄₅₆₇₈₉";
const cifras = (t: string, con: string) => [...t].map((c) => (c === "-" ? "⁻" : con[Number(c)]!)).join("");
/** Entre paréntesis, si lleva algo más que un número o una palabra. */
const junto = (t: string) => (/^[\p{L}\p{N}.,%°²³√π]*$/u.test(t.trim()) || /^\([^()]*\)$/.test(t.trim()) ? t.trim() : `(${t.trim()})`);

function legible(f: string): string {
  let s = f.replace(/\\\\(\[[^\]\n]{0,20}\])?/g, "\n").replace(/\\(?:begin|end)\s*\{[a-zA-Z*]{1,20}\}(?:\{[^{}\n]{0,20}\})?/g, "").replace(/\\([%$#])/g, (_, c: string) => (c === "$" ? "\u0001" : c))
    .replace(/\\[,;: ]/g, " ").replace(/\\!/g, "").replace(/\\([{}])/g, (_, c: string) => (c === "{" ? "\u0002" : "\u0003")).replace(/\\&/g, "\u0004").replace(/&/g, " ").replace(/\*/g, "×");
  for (let i = 0, antes = ""; i < 6 && antes !== s; i++) { // de dentro afuera: lo de unas llaves puede llevar otras
    antes = s;
    s = s.replace(/\\(?:text|textbf|textit|textrm|mathrm|mathbf|mathit|mathsf|mathbb|mathcal|operatorname|boxed|mbox|overline|underline|vec|hat|bar)\s*\{([^{}]*)\}/g, "$1")
      .replace(/\\[dtc]?frac\s*\{([^{}]*)\}\s*\{([^{}]*)\}/g, (_, a: string, b: string) => `${junto(a)}/${junto(b)}`)
      .replace(/\\sqrt\s*(?:\[([^\]\n]{0,10})\])?\s*\{([^{}]*)\}/g, (_, n: string | undefined, x: string) => `${n && /^\d+$/.test(n) ? cifras(n, ARRIBA) : ""}√${junto(x)}`)
      .replace(/\^\s*(?:\{\s*\\circ\s*\}|\\circ(?![a-zA-Z]))/g, "°")
      .replace(/\^\s*(?:\{([^{}]*)\}|([\p{L}\p{N}]))/gu, (_, a: string | undefined, b: string | undefined) => { const e = (a ?? b ?? "").trim(); return /^-?\d+$/.test(e) ? cifras(e, ARRIBA) : `^${junto(e)}`; })
      .replace(/_\s*(?:\{([^{}]*)\}|([\p{L}\p{N}]))/gu, (_, a: string | undefined, b: string | undefined) => { const e = (a ?? b ?? "").trim(); return /^\d+$/.test(e) ? cifras(e, ABAJO) : ` ${e}`; });
  }
  s = s.replace(/\\([a-zA-Z]+)\s?/g, (todo, n: string) => (n in SIGNOS ? SIGNOS[n]! + (/\s$/.test(todo) && SIGNOS[n] ? " " : "") : `${n} `)).replace(/[{}\\]/g, "")
    .replace(/\u0001/g, "$").replace(/\u0002/g, "{").replace(/\u0003/g, "}").replace(/\u0004/g, "&");
  // Un signo menos con espacio al principio de una línea parecería una lista.
  return s.split("\n").map((l) => l.replace(/[ \t\u00a0]+/g, " ").trim().replace(/^([-+])\s+/, "$1")).filter(Boolean).join("\n");
}

/** Entre dos «$» sueltos puede haber dinero («de 5$ a 10$»): solo es una cuenta si lo parece. */
const pareceCuenta = (t: string) => /\\[a-zA-Z]|[=^_+×*/<>]/.test(t) || /^[a-zA-Z]$|^-?\d+(?:[.,]\d+)?$/.test(t);

function deTexto(t: string): string {
  let s = t.replace(/\$\$([\s\S]{1,3000}?)\$\$/g, (_, f: string) => legible(f)).replace(/\\\[([\s\S]{1,3000}?)\\\]/g, (_, f: string) => legible(f)).replace(/\\\(([\s\S]{1,1000}?)\\\)/g, (_, f: string) => legible(f));
  // Mientras escribe, la última puede estar a medias.
  s = s.replace(/(?:\$\$|\\\[)((?:(?!\n\s*\n)[\s\S]){0,3000})$/, (_, f: string) => legible(f));
  // Entre dos «$» sueltos. Lo que va delante se recoge y se devuelve: buscar hacia atrás no lo entiende Safari hasta la 16.4, y la respuesta se quedaría a medias.
  s = s.replace(/(^|[^$\\])\$(?![\s$])([^$\n]{0,399}?[^\s\\$])\$(?!\$)/g, (todo, antes: string, f: string) => (/\\[a-zA-Z]/.test(f) ? antes + legible(f) : todo)); // con una orden de LaTeX dentro no puede ser dinero
  return s.replace(/(^|[^\p{L}\p{N}$\\])\$(?![\s$])([^$\n]{0,399}?[^\s\\$])\$(?![\p{L}\p{N}$])/gu, (todo, antes: string, f: string) => (pareceCuenta(f) ? antes + legible(f) : todo));
}

/** Pasa a texto corriente las cuentas de una respuesta. Lo que va como código no se toca. */
export function sinFormulas(texto: string): string {
  if (!/[$\\]/.test(texto)) return texto;
  return texto.split(/(^[ \t]*(?:```|~~~)[\s\S]*?(?:^[ \t]*(?:```|~~~)[ \t]*$|$(?![\s\S]))|`[^`\n]+`)/m).map((p, i) => (i % 2 ? p : deTexto(p))).join("");
}
