# Límites reales, con cuentas (generado por limites.py)

**[M]** medido por nosotros, **[P]** publicado, **[C]** calculado, **[S]** supuesto. No se ha ejecutado ningún modelo para esta tabla.

## 1. Qué hace cada equipo con Qwen3.5-4B (4.000 M)

| Equipo | Escribe una a una (fichas/s) | Escribe en lote | Aprende con LoRA | Aprende entero | Vatios | Luz por 1 M escritas (€) | Alquiler por 1 M escritas (€) | Luz por 1 M aprendidas (€) | Alquiler por 1 M aprendidas (€) |
|---|---|---|---|---|---|---|---|---|---|
| Portátil 8 GB | 6,8 | 10,2 | no cabe | no cabe | 30 | 0,205 | – | – | – |
| Portátil/PC 16-32 GB | 8,4 | 12,6 | 14,5 | no cabe | 45 | 0,249 | – | 0,216 | – |
| Mac M4 (16 GB) | 37,8 | 130 | 124 | no cabe | 42 | 0,023 | – | 0,024 | – |
| PC RTX 3060 12 GB | 99,9 | 290 | 441 | no cabe | 250 | 0,060 | 0,055 | 0,039 | 0,036 |
| PC RTX 4090 | 246 | 2.709 | 2.912 | 1.963 (con parte en la memoria del PC) | 550 | 0,014 | 0,042 | 0,013 | 0,039 |
| Máquina 8 × H100 | 365 | 69.120 | 215.839 | 145.455 | 10.200 | 0,010 | 0,092 | 0,003 | 0,030 |

### Qué tarea puede hacer cada equipo

| Equipo | Escribir | Repasar leyendo (fichas/s; veces más rápido que escribir una a una) | Aprender con LoRA | Aprender entero | Sostener un trozo de un modelo grande |
|---|---|---|---|---|---|
| Portátil 8 GB | sí | sí, 18 (×2,6) | no | no | hasta ~4 GB |
| Portátil/PC 16-32 GB | sí | sí, 58 (×6,9) | sí | no | hasta ~12-24 GB |
| Mac M4 (16 GB) | sí | sí, 431 (×11) | justo de memoria | no | hasta ~10 GB |
| PC RTX 3060 12 GB | sí | sí, 4.738 (×47) | justo de memoria | no | hasta ~11 GB |
| PC RTX 4090 | sí | sí, 29.061 (×118) | sí | sí, apoyándose en la memoria del PC | hasta ~22 GB |
| Máquina 8 × H100 | sí | sí, 177.274 (×486) | sí | sí | hasta ~600 GB: el modelo grande entero |

Aprovechamiento supuesto al aprender: tarjetas de casa 26 % del máximo (entre 13 % y 54 %, los dos medidos por otros); H100 41 %. El margen real de las tarjetas de casa es de ×2 arriba o abajo. Portátiles, escritura en lote: ×1,5 sobre una a una es un supuesto [S], nadie lo ha medido; un portátil moderno con memoria DDR5 puede ir al doble de lo que pone aquí.

## 2. A cuántos portátiles de 16-32 GB equivale

| Equipo | Escribiendo una a una | Escribiendo en lote | Aprendiendo con LoRA | Luz de esos portátiles frente al equipo (lote) |
|---|---|---|---|---|
| Mac M4 (16 GB) | 4 | 10 | 9 | ×11 |
| PC RTX 3060 12 GB | 12 | 23 | 30 | ×4,1 |
| PC RTX 4090 | 29 | 215 | 201 | ×18 |
| Máquina 8 × H100 | 43 | 5.486 | 14.865 | ×24 |

## 3. Modelo de 35.000 M (mezcla, 3.000 M activos)

| Equipo | Una a una (fichas/s) | En lote (fichas/s) |
|---|---|---|
| Portátil 8 GB | no cabe | no cabe |
| Portátil/PC 16-32 GB | 10,0 | 15,0 |
| Mac M4 (16 GB) | no cabe | no cabe |
| PC RTX 3060 12 GB | 23,0 | 40,0 |
| PC RTX 4090 | 75,0 | 2.259 |
| Máquina 8 × H100 | 200 | 43.464 |

Memoria: 4B unos 4,3 GB [M]; LoRA del 4B unos 10 GB en bf16 [P Unsloth]; 4B entero unos 37 GB [C: pesos + cambios + dos memorias de Adam]; 35B unos 20-22 GB en 4 bits y 72 GB en bf16 [P/C].

## 4. Segundos de cálculo por cada segundo de red: mediana mundial (68,0 subida / 135 bajada Mb/s; 50 ms ida y vuelta entre casas [S])

En negrita, por debajo de 1: manda la red. Texto y semilla se mandan sin parar el cálculo, así que ahí la espera no cuenta.

| Forma de cooperar | Portátil 8 GB | Portátil/PC 16-32 GB | Mac M4 (16 GB) | PC RTX 3060 12 GB | PC RTX 4090 | Máquina 8 × H100 |
|---|---|---|---|---|---|---|
| Texto (respuesta + probabilidades, 6 bytes/ficha + 2 kB por cada 1.000 fichas) | > 100.000 | 84.313 | 8.184 | 3.669 | 392 | 15,4 |
| Semilla y nota (100 bytes por prueba de 100 ejercicios) | > 100.000 | > 100.000 | > 100.000 | > 100.000 | > 100.000 | 28.818 |
| Añadido de 60 MB en cada paso | no cabe | 194 | 22,7 | 6,4 | **0,97** | **0,013** |
| Añadido de 60 MB cada 30 pasos | no cabe | 5.808 | 681 | 191 | 29,0 | **0,39** |
| Todo el modelo (9,3 GB) cada 30 pasos | no cabe | no cabe | no cabe | no cabe | **0,28** | **0,0037** |
| Todo el modelo, comprimido ×146, cada 30 pasos | no cabe | no cabe | no cabe | no cabe | 40,6 | **0,55** |
| Partido en 4, ficha a ficha | 1,4 | 1,2 | **0,26** | **0,098** | **0,040** | **0,027** |
| Partido en 4, 64 textos a la vez | 24,7 | 20,0 | 1,9 | **0,87** | **0,093** | **0,0036** |
| Partido en 4, aprendiendo | 46,6 | 14,3 | 1,7 | **0,47** | **0,071** | **0,0010** |

## 4. Segundos de cálculo por cada segundo de red: mediana de España (222 subida / 274 bajada Mb/s; 50 ms ida y vuelta entre casas [S])

En negrita, por debajo de 1: manda la red. Texto y semilla se mandan sin parar el cálculo, así que ahí la espera no cuenta.

| Forma de cooperar | Portátil 8 GB | Portátil/PC 16-32 GB | Mac M4 (16 GB) | PC RTX 3060 12 GB | PC RTX 4090 | Máquina 8 × H100 |
|---|---|---|---|---|---|---|
| Texto (respuesta + probabilidades, 6 bytes/ficha + 2 kB por cada 1.000 fichas) | > 100.000 | > 100.000 | 26.695 | 11.968 | 1.279 | 50,1 |
| Semilla y nota (100 bytes por prueba de 100 ejercicios) | > 100.000 | > 100.000 | > 100.000 | > 100.000 | > 100.000 | 93.994 |
| Añadido de 60 MB en cada paso | no cabe | 521 | 61,0 | 17,1 | 2,6 | **0,035** |
| Añadido de 60 MB cada 30 pasos | no cabe | 15.623 | 1.831 | 514 | 77,9 | 1,1 |
| Todo el modelo (9,3 GB) cada 30 pasos | no cabe | no cabe | no cabe | no cabe | **0,75** | **0,010** |
| Todo el modelo, comprimido ×146, cada 30 pasos | no cabe | no cabe | no cabe | no cabe | 110 | 1,5 |
| Partido en 4, ficha a ficha | 1,5 | 1,2 | **0,26** | **0,099** | **0,040** | **0,027** |
| Partido en 4, 64 textos a la vez | 42,6 | 34,5 | 3,3 | 1,5 | **0,16** | **0,0063** |
| Partido en 4, aprendiendo | 152 | 46,6 | 5,5 | 1,5 | **0,23** | **0,0031** |

## 4. Segundos de cálculo por cada segundo de red: móvil, mediana mundial (14,0 subida / 110 bajada Mb/s; 80 ms ida y vuelta entre casas [S])

En negrita, por debajo de 1: manda la red. Texto y semilla se mandan sin parar el cálculo, así que ahí la espera no cuenta.

| Forma de cooperar | Portátil 8 GB | Portátil/PC 16-32 GB | Mac M4 (16 GB) | PC RTX 3060 12 GB | PC RTX 4090 | Máquina 8 × H100 |
|---|---|---|---|---|---|---|
| Texto (respuesta + probabilidades, 6 bytes/ficha + 2 kB por cada 1.000 fichas) | 21.431 | 17.349 | 1.684 | 755 | 80,7 | 3,2 |
| Semilla y nota (100 bytes por prueba de 100 ejercicios) | > 100.000 | > 100.000 | > 100.000 | > 100.000 | > 100.000 | 5.930 |
| Añadido de 60 MB en cada paso | no cabe | 53,3 | 6,3 | 1,8 | **0,27** | **0,0036** |
| Añadido de 60 MB cada 30 pasos | no cabe | 1.600 | 188 | 52,6 | 8,0 | **0,11** |
| Todo el modelo (9,3 GB) cada 30 pasos | no cabe | no cabe | no cabe | no cabe | **0,076** | **0,0010** |
| Todo el modelo, comprimido ×146, cada 30 pasos | no cabe | no cabe | no cabe | no cabe | 11,1 | **0,15** |
| Partido en 4, ficha a ficha | **0,86** | **0,69** | **0,15** | **0,058** | **0,024** | **0,016** |
| Partido en 4, 64 textos a la vez | 6,9 | 5,6 | **0,54** | **0,24** | **0,026** | **0,0010** |
| Partido en 4, aprendiendo | 9,6 | 2,9 | **0,34** | **0,097** | **0,015** | **0,0002** |

## 5. Desde qué punto manda la red (mediana mundial)

- Subir y bajar 60 MB: 10,7 s. Todo el 4B: 28 min; comprimido ×146: 11,3 s. Todo el 35B: 3,5 h; comprimido: 1,5 min.
- Pasos de 30.000 fichas que hay que hacer entre envíos para que la red gaste como mucho el 10 % del tiempo (pasos = 9 × segundos de red × fichas/s ÷ 30.000):

| Equipo | Añadido 60 MB | Todo el 4B | Todo el 4B comprimido ×146 |
|---|---|---|---|
| Portátil 8 GB | no cabe | no cabe | no cabe |
| Portátil/PC 16-32 GB | 1 | no cabe | no cabe |
| Mac M4 (16 GB) | 1 | no cabe | no cabe |
| PC RTX 3060 12 GB | 2 | no cabe | no cabe |
| PC RTX 4090 | 10 | 972 | 7 |
| Máquina 8 × H100 | 692 | 72.001 | 494 |

- Partido en 4 trozos: la red no deja pasar de 9,8 fichas/s ficha a ficha, 252 con 64 textos a la vez, 1.660 con muchos lotes encadenados y 830 aprendiendo, tengan la tarjeta que tengan (en España, 5.414 y 2.707). Con 100 ms de ida y vuelta, 4,9 ficha a ficha.
- Texto: la subida mediana mundial da para 1.062.344 fichas/s; la máquina de 8 H100 escribe 69.120 (7 % de la línea).
- Bajar el modelo una vez (2,74 GB): 2,7 min; el 35B en 4 bits (~21 GB): 21 min.
- Ciclo de prueba (3 M fichas escritas + 3 M aprendidas): Portátil/PC 16-32 GB 124 h; Mac M4 (16 GB) 13,1 h; PC RTX 3060 12 GB 4,8 h; PC RTX 4090 0,59 h; Máquina 8 × H100 0,016 h.
- Quien junta los añadidos también tiene límite: 1.000 equipos × 60 MB = 60 GB por ronda, 8 min con una línea de 1 Gb/s; comprimidos ×146, 3,3 s.

## 6. Qué frena más en cada forma

| Forma | Lo que frena | Número |
|---|---|---|
| Mandar texto | El cálculo: escribir fichas | Por cada segundo de red, 84.313 s de cálculo en un portátil y 392 en una RTX 4090 |
| Semilla y nota | El cálculo, y cuántas pruebas hacen falta para que el azar no tape la mejora | La red no llega a notarse |
| Añadido de 60 MB cada paso | La subida, desde la RTX 4090 | 10,7 s de red por paso; una RTX 4090 tarda 10,3 s en aprender ese paso |
| Añadido de 60 MB cada 30 pasos | El cálculo, salvo en la máquina de 8 H100 | La RTX 4090 pierde el 3 % en red |
| Todo el modelo | La subida | 28 min por envío; comprimido ×146, 11,3 s |
| Modelo partido | La espera entre casas | Tope de 9,8 fichas/s ficha a ficha |

## 7. Comprobación de estas cuentas con casos reales

- Covenant-72B: 72.000 M × 2 bytes ÷ 146 = 0,99 GB; a 110 Mb/s son 72 s. Ellos midieron 70 s. La cuenta cuadra.
- INTELLECT-2: 62 GB en 14 min son 590 Mb/s; dicen ~590. Cuadra.
- Petals: pasar de <5 ms a 100 ms añadió 70 ms por servidor con 3 y 79 ms con 12; nuestra fórmula pone 50 ms. Partir el modelo es en la práctica 1,4-1,6 veces peor que en nuestras tablas.

Antes que todo eso está la memoria: decide qué tarea puede hacer cada equipo.

## Fuentes

- [nuestro] Medido por nosotros (29-12-2026): 2 núcleos de servidor 6,8 fichas/s escribiendo y 17,8 leyendo; 4,3 GB; 7,37 y 14,9 GFLOP por ficha
- [eurostat] Eurostat nrg_pc_204, banda 2.500-4.999 kWh, con impuestos, 2026-S1: España 0,2509 €/kWh, UE 0,2832 (actualizado 19-10-2026) https://ec.europa.eu/eurostat/databrowser/view/nrg_pc_204
- [bce] BCE, cambio de referencia 29-12-2026: 1 € = 1,0662 $ https://www.ecb.europa.eu/stats/eurofxref/eurofxref-daily.xml
- [ookla-mundo] Ookla vía ISPreview, dic. 2026: mundo fijo 134,75 bajada / 67,99 subida Mb/s, 8 ms; móvil 110,41 / 13,99, 24 ms https://www.ispreview.co.uk/index.php/2026/12/2026-vs-2025-uk-fixed-broadband-and-mobile-speeds-vs-the-world.html
- [ookla-es] Ookla mayo 2026 vía ISPreview (jul. 2026): España fijo 273,81 / 221,76 Mb/s, 11 ms https://www.ispreview.co.uk/index.php/2026/07/the-32-fifa-world-cup-2026-countries-ranked-by-fixed-broadband-speed.html
- [llama-nv] llama.cpp n.º 15013, Llama-2-7B Q4_0: RTX 3060 76,9 fichas/s; RTX 4090 189; H100 280,7 https://github.com/ggml-org/llama.cpp/discussions/15013
- [llama-mac] llama.cpp n.º 4167: lectura M4 221 fichas/s, M2 Ultra 1.238 https://github.com/ggml-org/llama.cpp/discussions/4167
- [omlx] oMLX (comunidad), Qwen3.5-4B 4 bits en M4 de 16 GB: 37,8 fichas/s sola y 129,8 con 4 a la vez, lee 431, pico 7,1 GB https://omlx.ai/benchmarks/performance/ooj7c5n1 ; versión anterior 36,1 y 92,2 https://omlx.ai/benchmarks/performance/jm6wd8bv (leídos en el buscador; la página no abre desde aquí)
- [unsloth] Unsloth: LoRA de Qwen3.5-4B en bf16 pide unos 10 GB y entrenar entero 4 veces más https://unsloth.ai/docs/fr/modeles/qwen3.5/fine-tune (leído en el buscador)
- [cpu] Qwen3.5-4B Q4_K_M en procesador: 8,37 escribiendo, 58,08 leyendo, en un servidor compartido https://deemwar-products.github.io/llama-cpu-benchmarks/api/summary.json ; otra medida, 8,48 https://bkataru.github.io/igllama/showcase/qwen35-small/ (leídos en el buscador; no son portátiles)
- [spheron] Spheron, Llama 3.1 8B bf16, vLLM, 32 a la vez: RTX 4090 1.422 y H100 SXM 4.536 fichas/s; Qwen3.6-35B-A3B FP8 en H100 5.433 (21-11-2026) https://www.spheron.network/tools/llm-benchmarks/ (leído en el buscador)
- [3060-lote] SpecPicks, 8B en RTX 3060 con vLLM: 124 (4 a la vez) a 180 (8 a la vez) fichas/s; fuente floja https://specpicks.com/reviews/vllm-rtx-3060-12gb-single-user-2026
- [35b] 35B-A3B una a una: procesador 5,6-18,4; RTX 3060 con memoria del PC ~23 https://jeanfbrito.github.io/posts/running-qwen3.6-35b-moe-rtx3060-ncmoe/ ; RTX 4090 68-120; en lote RTX 4090 2.259 (Qwen3-Coder-30B-A3B AWQ, CloudRift). Leído en el buscador
- [nemo] NVIDIA NeMo Automodel, H100, Llama3 8B LoRA: 12.473 fichas/s, 402 TFLOP/s https://docs.nvidia.com/nemo/automodel/latest/performance/performance-summary
- [llmq] LLMQ, arXiv 2512.15306: cuatro RTX 4090, 14B entero, 7.800 fichas/s, 54 % del máximo https://arxiv.org/abs/2512.15306
- [4060] arXiv 2509.12229: RTX 4060, Qwen2.5-1.5B, 628 fichas/s https://arxiv.org/abs/2509.12229
- [mlx] Apple mlx-examples/lora: M2 Ultra ~475 fichas/s; M1 Max ~250 https://github.com/ml-explore/mlx-examples/blob/main/lora/README.md
- [hf-config] Hugging Face: Qwen3.5-4B 9,32 GB y ancho 2560; Qwen3.5-35B-A3B 71,9 GB y ancho 2048 https://huggingface.co/Qwen/Qwen3.5-4B
- [precios] Vast.ai, ofertas de hoy (29-12-2026 20:46 UTC), mediana: RTX 3060 0,061 $/h (64), RTX 4090 0,433 (64), 8×H100 24,53. Runpod: RTX 4090 0,34-0,89; H100 SXM 2,69-4,39 https://api.runpod.io/graphql
- [vatios] RTX 3060 170 W y RTX 4090 450 W + resto del PC [S 80-100 W]; 8×H100 máx. 10,2 kW https://docs.nvidia.com/dgx-superpod/design-guides/dgx-superpod-data-center-design-h100/latest/electrical.html ; Mac mini M4 42 W medidos https://www.jeffgeerling.com/blog/2024/m4-mac-minis-efficiency-incredible/ ; portátiles [S] a partir de 28 W sostenidos del chip
- [covenant] Covenant-72B, arXiv 2603.08163: 20 min de cálculo + 70 s de red cada 30 pasos (94,5 %), límite 500/110 Mb/s, cambios comprimidos ×146 https://arxiv.org/abs/2603.08163 ; INTELLECT-1: 38 min + 8,3 min cada 100 pasos (82,1 %)
- [petals] Petals, arXiv 2209.01188, tabla 3 (176B, 3 servidores A100): 1,71 pasos/s con 1 Gb/s y <5 ms; 1,23 con 100 Mb/s y 100 ms; 12 servidores 1,24 -> 0,57; 14 reales 0,83 https://arxiv.org/abs/2209.01188
- [intellect2] INTELLECT-2, arXiv 2505.07291: repartir 62 GB de pesos tardó 14 min de media (~590 Mb/s) sin parar el cálculo https://arxiv.org/abs/2505.07291
