import assert from "node:assert/strict";
import { test } from "node:test";
import { sinFormulas as f } from "../src/formulas.ts";

test("las cuentas de la IA se leen como texto corriente", () => {
  for (const [a, b] of [
    ["una docena es:\n$$12 / 2 = 6 \\text{ huevos por caja}$$\nAhora", "una docena es:\n12 / 2 = 6 huevos por caja\nAhora"],
    ["$$48 / 6 = 8$$", "48 / 6 = 8"],
    ["$$\n3 \\times 8 = 24\n$$", "3 × 8 = 24"],
    ["\\[ 3 \\times 12 + 25 = 61 \\]", "3 × 12 + 25 = 61"],
    ["El \\(15\\,\\%\\) de 240 es \\(36\\).", "El 15 % de 240 es 36."],
    ["son $\\frac{1}{2}$ y $\\frac{a+b}{2}$", "son 1/2 y (a+b)/2"],
    ["$x^2 + y^{10} = z_1$", "x² + y¹⁰ = z₁"],
    ["$\\sqrt{16} = 4$ y $\\sqrt{a+b}$", "√16 = 4 y √(a+b)"],
    ["A $25^\\circ$C, y $90^{\\circ}$", "A 25°C, y 90°"],
    ["$$\\begin{aligned} a &= 1 + 2 \\\\ b &= 3 \\end{aligned}$$", "a = 1 + 2\nb = 3"],
    ["$\\boxed{8}$", "8"],
    ["$$\\frac{100}{\\frac{1}{4}} = 400$$", "100/(1/4) = 400"],
    ["$$- 5 + 3 = -2$$", "-5 + 3 = -2"],
    ["$2 * 3 * 4 = 24$", "2 × 3 × 4 = 24"],
    ["la incógnita $x$ vale $7$", "la incógnita x vale 7"],
    ["$\\text{precio} \\leq 10 \\cdot n$", "precio ≤ 10 · n"],
  ] as const) assert.equal(f(a), b);
});

test("el dinero y el código no se tocan", () => {
  for (const t of [
    "Cuesta $5 y luego $10.", "Entre $20 y $30, o $5-$10.", "Son 5$ y 10$.", "Vale $1.000.000", "Paga $5 = lo de siempre, y $6 más",
    "Usa `$x = $y + 1;` en PHP", "```bash\necho $HOME $USER\nx=$((1+2))\n```", "~~~\n$$a$$\n~~~", "C:\\Users\\ana", "sin nada", "",
  ]) assert.equal(f(t), t);
});

test("mientras escribe, una cuenta a medias no enseña los signos", () => {
  const todo = "Son:\n\n$$12 / 2 = 6 \\text{ huevos}$$\n\nY ya.";
  for (let i = 1; i <= todo.length; i++) assert.ok(!f(todo.slice(0, i)).includes("$$"), todo.slice(0, i));
  assert.equal(f("Son $$12 / 2 = 6"), "Son 12 / 2 = 6");
  assert.equal(f("Uno $$1+1\n\nOtro párrafo, sin cerrar"), "Uno $$1+1\n\nOtro párrafo, sin cerrar"); // se ve tal como vino: no se pierde nada
});

test("una respuesta larga o rara no lo atasca", () => {
  const t0 = performance.now();
  for (const x of ["$".repeat(20000), "\\frac{".repeat(5000), "$$" + "{".repeat(20000), "\\(".repeat(8000), "`".repeat(9999) + "$a$", "$a ".repeat(8000), "\\[" + "\\text{".repeat(3000), ("$$" + "x^{".repeat(900) + "$$").repeat(10)]) f(x);
  assert.ok(performance.now() - t0 < 1500, `${performance.now() - t0} ms`);
});
