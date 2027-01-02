import { test } from "node:test"; import assert from "node:assert/strict";
import { CELDAS, celdas } from "../src/planeta.ts";
test("celdas", () => { const c = celdas(); assert.equal(c.length, CELDAS); assert.equal(c.filter((x) => x.esquinas.length === 5).length, 12); assert.ok(c.every((x) => [5, 6].includes(x.esquinas.length)));
  for (const { centro: o, esquinas: e } of c) for (let k = 0; k < e.length; k++) { const a = e[k]!, b = e[(k + 1) % e.length]!; const u = [a[0]-o[0],a[1]-o[1],a[2]-o[2]], v=[b[0]-o[0],b[1]-o[1],b[2]-o[2]]; const n=[u[1]*v[2]-u[2]*v[1],u[2]*v[0]-u[0]*v[2],u[0]*v[1]-u[1]*v[0]]; assert.ok(n[0]*o[0]+n[1]*o[1]+n[2]*o[2] > 0, "del revés"); } });
