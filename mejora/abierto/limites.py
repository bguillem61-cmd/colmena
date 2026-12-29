#!/usr/bin/env python3
"""Limites reales de una IA hecha con ordenadores de muchas personas. Solo biblioteca estandar. Uso: python3 limites.py [salida.md]
Cada dato de entrada lleva marca: [M]=medido por nosotros, [P]=publicado (fuente en FUENTES), [C]=calculado aqui, [S]=supuesto nuestro."""
import sys, math

# ---------- datos generales ----------
LUZ = 0.2509            # EUR/kWh, hogar Espana, 1.er semestre 2026, impuestos incluidos [P eurostat]
USD_EUR = 1.0662        # dolares por euro, 29-12-2026 [P bce]
GF_ADELANTE = 7.37      # GFLOP por ficha hacia delante, Qwen3.5-4B [M]
GF_LORA = 14.9          # GFLOP por ficha aprendiendo con LoRA [M]
GF_ENTERO = 3 * GF_ADELANTE            # delante + detras completo [C]
PESOS_4B = 9.32e9       # bytes, bf16 [P hf-config]
PESOS_35B = 71.9e9      # bytes, bf16 [P hf-config]
ANCHO_4B, ANCHO_35B = 2560, 2048       # numeros por ficha que salen de cada capa [P hf-config]
LORA = 60e6             # bytes del anadido r=16 [M, contexto]
FICHAS_RESP = 3e6 / 12800              # fichas por respuesta: 3 M / 12.800 [C, contexto]
PASO = 16 * 8 * FICHAS_RESP            # fichas por paso: 16 ejercicios x 8 respuestas = 30.000 [C]
COMPRIME = 146          # veces que SparseLoCo reduce los cambios en Covenant-72B [P covenant]

# ---------- aprovechamiento al aprender (parte del maximo de la tarjeta en bf16 denso) ----------
UTIL_BAJO = 628 * 4 * 1.54e9 / 30.2e12   # RTX 4060 aprendiendo Qwen2.5-1.5B a 628 fichas/s [P 4060] -> 13 %
UTIL_ALTO = 0.54                         # cuatro RTX 4090 con un modelo de 14B [P llmq]
UTIL_MED = math.sqrt(UTIL_BAJO * UTIL_ALTO)
UTIL_H100 = 402 / 989                    # H100, Llama3 8B LoRA: 402 TFLOP/s de 989 [P nemo]
def aprende(tflops, util, gf=GF_LORA): return tflops * 1e12 * util / (gf * 1e9)

# Mac M4 aprendiendo: 475 fichas/s en M2 Ultra (7B, 16 de 32 capas) [P mlx] x lectura M4/M2 Ultra (221/1238) [P llama-mac] x tamano
MAC_LORA = 475 * (221.29 / 1238.48) * ((14.5 + 14.5 / 2) / GF_LORA)
ESC_4B = 3.56 / 2.74      # Llama-2-7B Q4_0 (3,56 GB) -> Qwen3.5-4B Q4_K_M (2,74 GB): la escritura una a una va con la memoria [C]
B8_A_4B = 8.0 / 4.2       # Llama-3.1-8B -> 4B en lote [C]

# nombre, uno (fichas/s una a una), lote, aprende LoRA, vatios en el enchufe, alquiler USD/h, uno35, lote35, notas
E = [
 dict(n="Portátil 8 GB", uno=6.8, lote=6.8*1.5, lora=17.8/4, w=30, alq=None, u35=None, l35=None, mem=8, lee=17.8, cabe_lora=False, cabe_ent=False, trozo="hasta ~4 GB"),
 dict(n="Portátil/PC 16-32 GB", uno=8.4, lote=8.4*1.5, lora=58.08/4, w=45, alq=None, u35=10, l35=15, mem=32, lee=58.08, cabe_lora=True, cabe_ent=False, trozo="hasta ~12-24 GB"),
 dict(n="Mac M4 (16 GB)", uno=37.8, lote=129.8, lora=MAC_LORA, w=42, alq=None, u35=None, l35=None, mem=16, lee=431, cabe_lora=True, cabe_ent=False, trozo="hasta ~10 GB"),
 dict(n="PC RTX 3060 12 GB", uno=76.9*ESC_4B, lote=152*B8_A_4B, lora=aprende(25, UTIL_MED), w=250, alq=0.061, u35=23, l35=40, mem=12, lee=2408*14.5/GF_ADELANTE, cabe_lora=True, cabe_ent=False, trozo="hasta ~11 GB"),
 dict(n="PC RTX 4090", uno=189*ESC_4B, lote=1422*B8_A_4B, lora=aprende(165, UTIL_MED), w=550, alq=0.433, u35=75, l35=2259, mem=24, lee=14771*14.5/GF_ADELANTE, cabe_lora=True, cabe_ent=True, trozo="hasta ~22 GB"),
 dict(n="Máquina 8 × H100", uno=280.7*ESC_4B, lote=8*4536*B8_A_4B, lora=8*aprende(989, UTIL_H100), w=10200, alq=24.53, u35=200, l35=8*5433, mem=640, lee=8*11263*14.5/GF_ADELANTE, cabe_lora=True, cabe_ent=True, trozo="hasta ~600 GB: el modelo grande entero"),
]
# red: (subida Mb/s, bajada Mb/s, espera ida y vuelta entre dos casas en s [S])
REDES = [("mediana mundial", 67.99, 134.75, 0.050), ("mediana de España", 221.76, 273.81, 0.050), ("móvil, mediana mundial", 13.99, 110.41, 0.080)]
TROZOS = 4

FUENTES = {
 "nuestro": "Medido por nosotros (29-12-2026): 2 núcleos de servidor 6,8 fichas/s escribiendo y 17,8 leyendo; 4,3 GB; 7,37 y 14,9 GFLOP por ficha",
 "eurostat": "Eurostat nrg_pc_204, banda 2.500-4.999 kWh, con impuestos, 2026-S1: España 0,2509 €/kWh, UE 0,2832 (actualizado 19-10-2026) https://ec.europa.eu/eurostat/databrowser/view/nrg_pc_204",
 "bce": "BCE, cambio de referencia 29-12-2026: 1 € = 1,0662 $ https://www.ecb.europa.eu/stats/eurofxref/eurofxref-daily.xml",
 "ookla-mundo": "Ookla vía ISPreview, dic. 2026: mundo fijo 134,75 bajada / 67,99 subida Mb/s, 8 ms; móvil 110,41 / 13,99, 24 ms https://www.ispreview.co.uk/index.php/2026/12/2026-vs-2025-uk-fixed-broadband-and-mobile-speeds-vs-the-world.html",
 "ookla-es": "Ookla mayo 2026 vía ISPreview (jul. 2026): España fijo 273,81 / 221,76 Mb/s, 11 ms https://www.ispreview.co.uk/index.php/2026/07/the-32-fifa-world-cup-2026-countries-ranked-by-fixed-broadband-speed.html",
 "llama-nv": "llama.cpp n.º 15013, Llama-2-7B Q4_0: RTX 3060 76,9 fichas/s; RTX 4090 189; H100 280,7 https://github.com/ggml-org/llama.cpp/discussions/15013",
 "llama-mac": "llama.cpp n.º 4167: lectura M4 221 fichas/s, M2 Ultra 1.238 https://github.com/ggml-org/llama.cpp/discussions/4167",
 "omlx": "oMLX (comunidad), Qwen3.5-4B 4 bits en M4 de 16 GB: 37,8 fichas/s sola y 129,8 con 4 a la vez, lee 431, pico 7,1 GB https://omlx.ai/benchmarks/performance/ooj7c5n1 ; versión anterior 36,1 y 92,2 https://omlx.ai/benchmarks/performance/jm6wd8bv (leídos en el buscador; la página no abre desde aquí)",
 "unsloth": "Unsloth: LoRA de Qwen3.5-4B en bf16 pide unos 10 GB y entrenar entero 4 veces más https://unsloth.ai/docs/fr/modeles/qwen3.5/fine-tune (leído en el buscador)",
 "cpu": "Qwen3.5-4B Q4_K_M en procesador: 8,37 escribiendo, 58,08 leyendo, en un servidor compartido https://deemwar-products.github.io/llama-cpu-benchmarks/api/summary.json ; otra medida, 8,48 https://bkataru.github.io/igllama/showcase/qwen35-small/ (leídos en el buscador; no son portátiles)",
 "spheron": "Spheron, Llama 3.1 8B bf16, vLLM, 32 a la vez: RTX 4090 1.422 y H100 SXM 4.536 fichas/s; Qwen3.6-35B-A3B FP8 en H100 5.433 (21-11-2026) https://www.spheron.network/tools/llm-benchmarks/ (leído en el buscador)",
 "3060-lote": "SpecPicks, 8B en RTX 3060 con vLLM: 124 (4 a la vez) a 180 (8 a la vez) fichas/s; fuente floja https://specpicks.com/reviews/vllm-rtx-3060-12gb-single-user-2026",
 "35b": "35B-A3B una a una: procesador 5,6-18,4; RTX 3060 con memoria del PC ~23 https://jeanfbrito.github.io/posts/running-qwen3.6-35b-moe-rtx3060-ncmoe/ ; RTX 4090 68-120; en lote RTX 4090 2.259 (Qwen3-Coder-30B-A3B AWQ, CloudRift). Leído en el buscador",
 "nemo": "NVIDIA NeMo Automodel, H100, Llama3 8B LoRA: 12.473 fichas/s, 402 TFLOP/s https://docs.nvidia.com/nemo/automodel/latest/performance/performance-summary",
 "llmq": "LLMQ, arXiv 2512.15306: cuatro RTX 4090, 14B entero, 7.800 fichas/s, 54 % del máximo https://arxiv.org/abs/2512.15306",
 "4060": "arXiv 2509.12229: RTX 4060, Qwen2.5-1.5B, 628 fichas/s https://arxiv.org/abs/2509.12229",
 "mlx": "Apple mlx-examples/lora: M2 Ultra ~475 fichas/s; M1 Max ~250 https://github.com/ml-explore/mlx-examples/blob/main/lora/README.md",
 "hf-config": "Hugging Face: Qwen3.5-4B 9,32 GB y ancho 2560; Qwen3.5-35B-A3B 71,9 GB y ancho 2048 https://huggingface.co/Qwen/Qwen3.5-4B",
 "precios": "Vast.ai, ofertas de hoy (29-12-2026 20:46 UTC), mediana: RTX 3060 0,061 $/h (64), RTX 4090 0,433 (64), 8×H100 24,53. Runpod: RTX 4090 0,34-0,89; H100 SXM 2,69-4,39 https://api.runpod.io/graphql",
 "vatios": "RTX 3060 170 W y RTX 4090 450 W + resto del PC [S 80-100 W]; 8×H100 máx. 10,2 kW https://docs.nvidia.com/dgx-superpod/design-guides/dgx-superpod-data-center-design-h100/latest/electrical.html ; Mac mini M4 42 W medidos https://www.jeffgeerling.com/blog/2024/m4-mac-minis-efficiency-incredible/ ; portátiles [S] a partir de 28 W sostenidos del chip",
 "covenant": "Covenant-72B, arXiv 2603.08163: 20 min de cálculo + 70 s de red cada 30 pasos (94,5 %), límite 500/110 Mb/s, cambios comprimidos ×146 https://arxiv.org/abs/2603.08163 ; INTELLECT-1: 38 min + 8,3 min cada 100 pasos (82,1 %)",
 "petals": "Petals, arXiv 2209.01188, tabla 3 (176B, 3 servidores A100): 1,71 pasos/s con 1 Gb/s y <5 ms; 1,23 con 100 Mb/s y 100 ms; 12 servidores 1,24 -> 0,57; 14 reales 0,83 https://arxiv.org/abs/2209.01188",
 "intellect2": "INTELLECT-2, arXiv 2505.07291: repartir 62 GB de pesos tardó 14 min de media (~590 Mb/s) sin parar el cálculo https://arxiv.org/abs/2505.07291",
}

def n(x, d=None):
    if x is None: return "–"
    if d is None: d = 0 if abs(x) >= 100 else 1 if abs(x) >= 1 else 2 if abs(x) >= 0.1 else 3 if abs(x) >= 0.01 else 4
    s = f"{x:,.{d}f}".replace(",", " ").replace(".", ",").replace(" ", ".")
    return s
def razon(c, r):           # segundos de calculo por segundo de red
    q = c / r
    return f"**{n(q)}**" if q < 1 else (n(q) if q < 1e5 else "> 100.000")

def cuentas(e, red):
    _, up, dn, rtt = red
    up, dn = up * 1e6 / 8, dn * 1e6 / 8       # bytes/s
    f = {}
    f["Texto (respuesta + probabilidades, 6 bytes/ficha + 2 kB por cada 1.000 fichas)"] = (1000 / e["lote"], 8000 / up)
    f["Semilla y nota (100 bytes por prueba de 100 ejercicios)"] = (100 * FICHAS_RESP / e["lote"], 100 / up)
    lora = LORA / up + LORA / dn + rtt
    f["Añadido de 60 MB en cada paso"] = (PASO / e["lora"], lora)
    f["Añadido de 60 MB cada 30 pasos"] = (30 * PASO / e["lora"], lora)
    ent = e["lora"] * GF_LORA / GF_ENTERO
    todo = PESOS_4B / up + PESOS_4B / dn + rtt
    f["Todo el modelo (9,3 GB) cada 30 pasos"] = (30 * PASO / ent, todo)
    f["Todo el modelo, comprimido ×146, cada 30 pasos"] = (30 * PASO / ent, todo / COMPRIME)
    sal = ANCHO_4B * 2
    f["Partido en 4, ficha a ficha"] = (1 / e["uno"], TROZOS * (rtt / 2 + sal / up))
    f["Partido en 4, 64 textos a la vez"] = (64 / e["lote"], TROZOS * (rtt / 2 + 64 * sal / up))
    # un trozo de en medio sube dos cosas por ficha: lo que sale hacia delante y la correccion hacia atras
    f["Partido en 4, aprendiendo"] = (PASO / (TROZOS * e["lora"]), PASO * 2 * sal / up)
    return f

def main():
    L = ["# Límites reales, con cuentas (generado por limites.py)", "",
         "**[M]** medido por nosotros, **[P]** publicado, **[C]** calculado, **[S]** supuesto. No se ha ejecutado ningún modelo para esta tabla.", "",
         "## 1. Qué hace cada equipo con Qwen3.5-4B (4.000 M)", "",
         "| Equipo | Escribe una a una (fichas/s) | Escribe en lote | Aprende con LoRA | Aprende entero | Vatios | Luz por 1 M escritas (€) | Alquiler por 1 M escritas (€) | Luz por 1 M aprendidas (€) | Alquiler por 1 M aprendidas (€) |", "|---|---|---|---|---|---|---|---|---|---|"]
    for e in E:
        ent = e["lora"] * GF_LORA / GF_ENTERO
        h = 1e6 / e["lote"] / 3600; ha = 1e6 / e["lora"] / 3600
        al = e["alq"] / USD_EUR if e["alq"] else None
        cabe = "no cabe" if not e["cabe_ent"] else n(ent) + (" (con parte en la memoria del PC)" if e["mem"] == 24 else ""); apr = n(e["lora"]) if e["cabe_lora"] else "no cabe"
        L.append(f"| {e['n']} | {n(e['uno'])} | {n(e['lote'])} | {apr} | {cabe} | {n(e['w'],0)} | {n(h*e['w']/1000*LUZ,3)} | {n(h*al,3) if al else '–'} | {n(ha*e['w']/1000*LUZ,3) if e['cabe_lora'] else '–'} | {n(ha*al,3) if al else '–'} |")
    ref = E[1]
    L += ["", "### Qué tarea puede hacer cada equipo", "", "| Equipo | Escribir | Repasar leyendo (fichas/s; veces más rápido que escribir una a una) | Aprender con LoRA | Aprender entero | Sostener un trozo de un modelo grande |", "|---|---|---|---|---|---|"]
    for e in E:
        L.append(f"| {e['n']} | sí | sí, {n(e['lee'],0)} (×{n(e['lee']/e['uno'], 0 if e['lee']/e['uno']>=10 else 1)}) | {'sí' if e['cabe_lora'] and e['mem'] in (32, 24, 640) else 'justo de memoria' if e['cabe_lora'] else 'no'} | {'sí' if e['mem']==640 else 'sí, apoyándose en la memoria del PC' if e['cabe_ent'] else 'no'} | {e['trozo']} |")
    L += ["", f"Aprovechamiento supuesto al aprender: tarjetas de casa {n(100*UTIL_MED,0)} % del máximo (entre {n(100*UTIL_BAJO,0)} % y 54 %, los dos medidos por otros); H100 {n(100*UTIL_H100,0)} %. El margen real de las tarjetas de casa es de ×2 arriba o abajo. Portátiles, escritura en lote: ×1,5 sobre una a una es un supuesto [S], nadie lo ha medido; un portátil moderno con memoria DDR5 puede ir al doble de lo que pone aquí.",
          "", "## 2. A cuántos portátiles de 16-32 GB equivale", "", "| Equipo | Escribiendo una a una | Escribiendo en lote | Aprendiendo con LoRA | Luz de esos portátiles frente al equipo (lote) |", "|---|---|---|---|---|"]
    for e in E[2:]:
        k = e["lote"] / ref["lote"]
        L.append(f"| {e['n']} | {n(e['uno']/ref['uno'],0)} | {n(k,0)} | {n(e['lora']/ref['lora'],0)} | ×{n(k*ref['w']/e['w'],0 if k*ref['w']/e['w']>=10 else 1)} |")
    L += ["", "## 3. Modelo de 35.000 M (mezcla, 3.000 M activos)", "", "| Equipo | Una a una (fichas/s) | En lote (fichas/s) |", "|---|---|---|"]
    for e in E: L.append(f"| {e['n']} | {n(e['u35']) if e['u35'] else 'no cabe'} | {n(e['l35']) if e['l35'] else 'no cabe'} |")
    L += ["", "Memoria: 4B unos 4,3 GB [M]; LoRA del 4B unos 10 GB en bf16 [P Unsloth]; 4B entero unos 37 GB [C: pesos + cambios + dos memorias de Adam]; 35B unos 20-22 GB en 4 bits y 72 GB en bf16 [P/C]."]
    for red in REDES:
        L += ["", f"## 4. Segundos de cálculo por cada segundo de red: {red[0]} ({n(red[1])} subida / {n(red[2])} bajada Mb/s; {n(red[3]*1000,0)} ms ida y vuelta entre casas [S])", "", "En negrita, por debajo de 1: manda la red. Texto y semilla se mandan sin parar el cálculo, así que ahí la espera no cuenta.", "",
              "| Forma de cooperar | " + " | ".join(e["n"] for e in E) + " |", "|---|" + "---|" * len(E)]
        cs = [cuentas(e, red) for e in E]
        for k in cs[0]:
            ok = lambda e: e["cabe_ent"] if k.startswith("Todo el modelo") else e["cabe_lora"] if k.startswith("Añadido") else True
            L.append(f"| {k} | " + " | ".join(razon(*c[k]) if ok(e) else "no cabe" for c, e in zip(cs, E)) + " |")
    _, up, dn, rtt = REDES[0]; upb, dnb = up * 1e6 / 8, dn * 1e6 / 8
    tl = LORA / upb + LORA / dnb + rtt; tt = PESOS_4B / upb + PESOS_4B / dnb + rtt; t35 = PESOS_35B / upb + PESOS_35B / dnb
    cs0 = [cuentas(e, REDES[0])["Texto (respuesta + probabilidades, 6 bytes/ficha + 2 kB por cada 1.000 fichas)"] for e in E]
    L += ["", "## 5. Desde qué punto manda la red (mediana mundial)", "",
          f"- Subir y bajar 60 MB: {n(tl)} s. Todo el 4B: {n(tt/60,0)} min; comprimido ×146: {n(tt/COMPRIME)} s. Todo el 35B: {n(t35/3600)} h; comprimido: {n(t35/COMPRIME/60)} min.",
          f"- Pasos de {n(PASO,0)} fichas que hay que hacer entre envíos para que la red gaste como mucho el 10 % del tiempo (pasos = 9 × segundos de red × fichas/s ÷ {n(PASO,0)}):", "", "| Equipo | Añadido 60 MB | Todo el 4B | Todo el 4B comprimido ×146 |", "|---|---|---|---|"]
    for e in E:
        ent = e["lora"] * GF_LORA / GF_ENTERO
        L.append(f"| {e['n']} | {n(max(1,math.ceil(9*tl*e['lora']/PASO)),0) if e['cabe_lora'] else 'no cabe'} | {n(max(1,math.ceil(9*tt*ent/PASO)),0) if e['cabe_ent'] else 'no cabe'} | {n(max(1,math.ceil(9*tt/COMPRIME*ent/PASO)),0) if e['cabe_ent'] else 'no cabe'} |")
    tope1 = 1 / (TROZOS * (rtt / 2 + ANCHO_4B * 2 / upb)); tope64 = 64 / (TROZOS * (rtt / 2 + 64 * ANCHO_4B * 2 / upb)); topeb = upb / (ANCHO_4B * 2); topea = topeb / 2
    L += ["", f"- Partido en 4 trozos: la red no deja pasar de {n(tope1)} fichas/s ficha a ficha, {n(tope64)} con 64 textos a la vez, {n(topeb,0)} con muchos lotes encadenados y {n(topea,0)} aprendiendo, tengan la tarjeta que tengan (en España, {n(topeb*221.76/67.99,0)} y {n(topea*221.76/67.99,0)}). Con 100 ms de ida y vuelta, {n(1/(TROZOS*(0.05+ANCHO_4B*2/upb)))} ficha a ficha.",
          f"- Texto: la subida mediana mundial da para {n(upb/8,0)} fichas/s; la máquina de 8 H100 escribe {n(E[5]['lote'],0)} ({n(100*E[5]['lote']*8/upb,0)} % de la línea).",
          f"- Bajar el modelo una vez (2,74 GB): {n(2.74e9/dnb/60)} min; el 35B en 4 bits (~21 GB): {n(21e9/dnb/60,0)} min.",
          f"- Ciclo de prueba (3 M fichas escritas + 3 M aprendidas): " + "; ".join(f"{e['n']} {n(3e6/e['lote']/3600+3e6/e['lora']/3600)} h" for e in E if e['cabe_lora']) + ".",
          f"- Quien junta los añadidos también tiene límite: 1.000 equipos × 60 MB = 60 GB por ronda, {n(60e9*8/1e9/60,0)} min con una línea de 1 Gb/s; comprimidos ×146, {n(60e9*8/1e9/COMPRIME)} s.",
          "", "## 6. Qué frena más en cada forma", "",
          "| Forma | Lo que frena | Número |", "|---|---|---|",
          f"| Mandar texto | El cálculo: escribir fichas | Por cada segundo de red, {n(cs0[1][0]/cs0[1][1],0)} s de cálculo en un portátil y {n(cs0[4][0]/cs0[4][1],0)} en una RTX 4090 |",
          "| Semilla y nota | El cálculo, y cuántas pruebas hacen falta para que el azar no tape la mejora | La red no llega a notarse |",
          f"| Añadido de 60 MB cada paso | La subida, desde la RTX 4090 | {n(tl)} s de red por paso; una RTX 4090 tarda {n(PASO/E[4]['lora'])} s en aprender ese paso |",
          f"| Añadido de 60 MB cada 30 pasos | El cálculo, salvo en la máquina de 8 H100 | La RTX 4090 pierde el {n(100*tl/(tl+30*PASO/E[4]['lora']),0)} % en red |",
          f"| Todo el modelo | La subida | {n(tt/60,0)} min por envío; comprimido ×146, {n(tt/COMPRIME)} s |",
          f"| Modelo partido | La espera entre casas | Tope de {n(tope1)} fichas/s ficha a ficha |",
          "", "## 7. Comprobación de estas cuentas con casos reales", "",
          f"- Covenant-72B: 72.000 M × 2 bytes ÷ 146 = {n(72e9*2/COMPRIME/1e9,2)} GB; a 110 Mb/s son {n(72e9*2/COMPRIME*8/110e6,0)} s. Ellos midieron 70 s. La cuenta cuadra.",
          f"- INTELLECT-2: 62 GB en 14 min son {n(62e9*8/840/1e6,0)} Mb/s; dicen ~590. Cuadra.",
          f"- Petals: pasar de <5 ms a 100 ms añadió {n((1/1.23-1/1.66)/3*1000,0)} ms por servidor con 3 y {n((1/0.57-1/1.24)/12*1000,0)} ms con 12; nuestra fórmula pone 50 ms. Partir el modelo es en la práctica 1,4-1,6 veces peor que en nuestras tablas.",
          "", "Antes que todo eso está la memoria: decide qué tarea puede hacer cada equipo.",
          "", "## Fuentes", ""] + [f"- [{k}] {v}" for k, v in FUENTES.items()]
    s = "\n".join(L) + "\n"
    open(sys.argv[1] if len(sys.argv) > 1 else "limites.md", "w", encoding="utf-8").write(s)
    print(s)
if __name__ == "__main__": main()
