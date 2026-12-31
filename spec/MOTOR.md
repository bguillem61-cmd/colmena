# Motor

Motor oficial `llama-server` de llama.cpp, compilación b13368 (= v1.2.0), sin modificar, como proceso hijo.
Go elige cada ficha a partir de las 64 mejores opciones y vuelve a hacer la misma cuenta al repasar.

- Tareas (monedas): SIN marca. Todo el ruido es `Gs` con `seed = SemillaIntento`. `T`, `min_p` y `k` del manifiesto.
- Conversación: CON marca de dos claves públicas y `seed = SemillaChat`. Temperatura mínima 0,5 para texto a personas.
- Exámenes: T = 0.
- Evidencia declarada: quien genera suma la evidencia por tramos (sección 6) igual que quien repasa, con los mismos candidatos y la ficha final si
  termina en `eog`, y la declara en milésimas en `w`. Una respuesta vacía es `{"f":[],"x":"eog","w":…}`: `f` nunca es `null` y `w` es la de esa única decisión.
- Memoria: los trabajos empiezan siempre de cero. En una conversación solo se aprovecha lo ya leído si la nueva contiene la anterior entera,
  pregunta y respuesta. Una conversación contestada se borra a los 2 minutos, también de la memoria del motor.
- Un fallo no deja copias de la memoria en el disco: el programa pone a 0 ese límite al empezar y el motor lo hereda (Linux y macOS).
- Interfaz de Go: `Info()`, `Fichas(texto)`, `Texto(fichas)`, `Generar(ctx, Peticion, func(ficha, pieza))`, `Revisar(ctx, Revision)`.
  Dos versiones: la real y una falsa para pruebas (modelo de mentira de la sección 3), que nunca se publica en los instaladores.

Lo que sigue es la especificación exacta revisada, en inglés.

=== 2. SAMPLING FORMULA (compatible by design with vLLM 0.31-0.34 'dual_key_gumbel', deduplicate_contexts 'all', alpha 0.1; not tested against vLLM) ===
Defaults: T=1.0, min_p=0.10, top_k=64, mark on. Allowed: T=0 or 0.3-1.2; min_p 0.05-0.20; top_k fixed; max_tokens 1024; prompt+answer 4,096.
seed: int64 supplied by the caller. Tasks use sorteo.SemillaIntento, chat uses sorteo.SemillaChat (see interno/sorteo).
Mark keys (public, fixed constants, 64-bit): A = 0x67c88665ad1b7f90; B = 0x0fcdc375f8b20c90.
KEY NOISE Gk(K,c,i), c = previous 4 token ids, oldest first, i = candidate id. P = standard Philox4x32-10.
  S = P(counter = [0x574D4358^c0, 4^c1, c2, c3], key = [low32(K), high32(K)])
  O = P(counter = [i>>2, S0, S1, S2], key = [low32(K)^S3, high32(K)^0x574D544B])
  u = float32(((O[i&3]>>8)+1)/16777217);  Gk = -ln(-ln(u))
JOB NOISE Gs(seed,pos,i): h=0; for each word k of [seed low32, seed high32, pos, i]: k*=0xCC9E2D51; k=rotl(k,15); k*=0x1B873593; h^=k; h=rotl(h,13); h=h*5+0xE6546B64. Then h^=16; h^=h>>16; h*=0x85EBCA6B; h^=h>>13; h*=0xC2B2AE35; h^=h>>16. u = float32((h+0.5)/2^32);  Gs = -ln(-log1p(-u))
SELECT the next token (float64 arithmetic; raw logits L are float32):
  N = tokens so far (prompt+answer); t = answer tokens so far; pos = N-1
  L[banned] = -inf;  z = L/T;  cut = max(z)+ln(min_p)
  C = ids with z >= cut, at most 64, ordered by z descending then id ascending
  if mark is off, or t<4, or the 4-gram c already preceded an earlier position of prompt+answer: g(i)=Gs(seed,pos,i)
  else K = B if ln(0.1)+Gs(seed,pos,1) > ln(0.9)+Gs(seed,pos,0), otherwise A;  g(i)=Gk(K,c,i)
  token = argmax over C of z+g, ties to the lowest id.  T=0: plain argmax of L, no mark.
Stop on: end token, max_tokens, cancel, or 'loop': for some block size b of 1 to 24, the last b*ceil(96/b) answer tokens are one block of b tokens repeated.
Why both uses survive: the auditor knows the seed and both keys, so all noise is recomputable; the detector needs only the two public keys. Repeated contexts use job noise, which avoids loops; SynthID-Text and vLLM do the same.

=== 3. GOLDEN VECTORS (computed today by my Python version; its Philox core matches the 3 published Random123 answers) ===
- Philox, all-zero counter and key -> 6627e8d5 e169c58d bc57ac4c 9b00dbd8.
- Gk(A,[10,20,30,40],262143) = -0.465785544;  Gk(B, same) = 1.395693985.
- Gs(0,0,0) = 0.352944997;  Gs(1,1,0) = 1.741158333;  Gs(0x0123456789ABCDEF,511,262143) = 0.339772992;  Gs(-1,7,106) = 0.328473498.
- Fake model for tests: L_i = float32(((i*7919 + last_token*104729) mod 10007)/1000), i=0..V-1, nothing banned.
- V=1000, prompt [2,105,2364,107,106,107,105,4368,107], T 1, min_p 0.10, seed 10, mark on, 24 tokens -> 76 323 668 278 170 461 837 799 834 663 171 631 277 436 465 544 289 65 102 295 505 643 903 697. Noise source per token (s = job): ssssAAABAAABAAAABAAAAABA.
- Checking that answer: sum m = 0, sum w = 23.612329, e = 3.0 (24 positions, all at the cap). With index 10 changed to 172: sum m = 5.0, sum w = 23.612332, largest margin 12.199838, m = 1 at indices 10-14.
- Same prompt, mark off, seed 123456789 -> 119 117 84 480 79 670 110 557 246 434 446 99 154 291 755 314 533 782 499 596 774 208 421 53.
- V=3, prompt [2,1,0], seed -5, min_p 0.0001, mark on, 60 tokens -> 101010101010101010101010101010110101102010101010101010101011; sources: 32 s, AAA, ssss, AAAA, 17 s (covers repeated contexts).
C++, Go and JavaScript must reproduce every token exactly and every number within 1e-6.

=== 6. CHECK, SCORE AND STARTING VERDICTS ===
For each answer token a, with the auditor's own logits and the same z, cut, C and g:
  best = max of z+g over the members of C with z >= cut+0.5, and best' over those with z >= cut+1.5 (the top token always counts in both)
  d = max(0, best' - (z_a+g_a));  m = 1 if a is banned or z_a < cut-1.5, otherwise min(1, max(0, best - (z_a+g_a)));  p = softmax of z over C;  w = 1 - sum(p^2)
  R = T^2 * sum(m)/sum(w).  For T=0 use z=L/0.25, g=0, T=0.25 and calibrate separately.
EVIDENCE BY SPANS (what is declared and paid): position i counts from 0; if the answer ends in 'eog', the end is one more position. Position i falls in span floor(i/32).
  e = sum over spans of min( sum of w in the span, 0.125 * positions of the span ).  The writer declares e in thousandths; the reviewer reports both suma_w (all of it) and suma_e.
  Why: 300 tokens of free text carry 65-125 of evidence and 37.5 are enough to be paid in full; without spans, an answer could be stretched with text anyone can guess.
VERDICT (integers; m, w, e, d = suma_m, suma_w, suma_e, max_d in thousandths; t = t_mil, or 250 when T=0; W = the evidence declared in the receipt, or none in chats).
  m' = m*t/1000*t/1000;  R = m*1000/w*t/1000*t/1000 (0 if w = 0; every division truncates, in that order)
  'mal'  if d*t/1000 > 8000, or w >= min_w and R > r_mal, or w < min_w and m' > 2000 + w/5, or W > e*5/4 + 500
  'duda' if w >= min_w and R > r_bien, or w < min_w and m' > 500 + w*8/100, or d > salto_d, or marca != "", or W > e*105/100 + 300
  'bien' otherwise. The first line that applies wins.
Why [M]: 98 real answers of Qwen 3.5 4B to exercises of the bank (26,459 tokens), written on x64 and reviewed on ARM. One token strayed 4.17, where both computers hesitated between
two digits of a long sum; the next one, 0.43. An honest computer must never be accused, so only 8 is called impossible. That answer had R = 106; the others, 39.5 at most, hence
r_bien = 50. None of the 98 is 'mal' and one is 'duda'. The declared evidence W is what gets paid, so claiming more than the reviewer measures is a false claim: between honest computers
it differs by 6.4 % at most, and no answer passes e*105/100 + 300 in either direction.
Why two bests: an option just inside the list on one computer can be just outside on the other. The end checks also use best'. Same in mejora/comun/muestreo.py. With cut+0.5
for both, 3 honest tokens per million passed d = 5 between x64 and ARM (Qwen 3.5 4B); this way none passes 2.
r_bien = 100 for Qwen 3.6 35B A3B [M]: a mixture of experts strays more. 16 answers of 160 tokens, written by a processor (EPYC 7542) and reviewed on a card (RTX 3060, Vulkan, some of the
experts in its cache; pruebas/resultados/cruzado-grande-2026-12-30.txt): R = 19 in all; 0 and 19 in the two long enough to use r_bien; the start-up check gives 40. None is 'mal' or 'duda'. The same
answers reviewed without what the network has learned: R = 416 in all; 456, 341 and 269 in the three long enough, so whoever skips it is 'mal'. A single pair of computers: measure more before opening.
salto_d = 1000 in every manifest [M]: of 4,169 honest Qwen answers long enough to be paid (x64 / ARM, recorded numbers), one passed it (1071); of 3,899 with Gemma, none (553).
With 3000 it paid to force one word so that the AI wrote whatever pays most.
[M] Honest answers through these rules (TestHonradasGrabadas; recorded numbers, 1 to 400 tokens, about 31,600 simulated answers per temperature and pair of computers):
  T=1: none is 'mal'. 'duda' (x64 / ARM): Gemma 4 E2B 0.2 %, Qwen 3.5 4B 0.4 %, nearly all of 8 tokens or fewer. Those are not paid; of the ones that are, 0.1 %.
  T=0: 6 % 'duda' with Qwen, and 41 'mal': these limits do not serve for exams yet.
[S] at the default settings: honest answers p99.9 = 0.047 (0.118 if real noise is 4 times larger); 8 honest answers p99.99 = 0.017 (0.054). Median R: smaller model 0.54, 2-bit-like 0.23, Q3-like 0.14, another Q4_0 conversion 0.075. The first three are caught within 8 answers, the last in about 95% of cases.
Two reviews of the same answer agree if sum |lp - lp'| <= 15*n + 255 (lp in 0..255 per token).
RESUMING. A check cut by a person's question, a restart or a power cut goes on from where it was. Keep the positions done, sum m, sum w, the sum of each span, max d, lp and the mark, and
save them every 32 positions. Later, read the prompt and the answer up to that point in one go, without scoring them again, and go on with the next position. The rules lose nothing
(TestRepasoReanudado cuts at every position), but the official engine rounds differently when it reads many tokens at once, so from the cut on the numbers move a little, as between two honest
types of computer; the verdict has margins for that. A check that is not finished says nothing: the work stays unconfirmed, never 'bien'.
Audit cost [E]: 3-10% of generation on NVIDIA; 25-40% on CPU, because answer tokens need all 35 layers and prompt tokens only 15.

=== 7. PUBLIC MARK DETECTOR ===
Tokenise the text and skip the first 4 tokens and repeated 4-grams. Each remaining token scores 0.9*(-ln(1-u_A)) + 0.1*(-ln(1-u_B)). With n tokens and total X, p = Q(n/0.82, X/0.82) (regularised upper gamma). Say 'probably from this AI' only if n >= 200 and p < 0.001, otherwise 'not conclusive'; never say 'human'.
[S] at 200 tokens and default settings: 56-97% found at 1% false alarms and 28-84% at 0.1%, depending on how predictable the text is. Published for the same two-key scheme: 63% at 0.1% with answers of about 150 tokens at T 0.7 [P].
Test false alarms on 2,000 human Spanish texts before publishing it.

=== 10. FALLBACK AND TRIGGERS ===
Same Go interface Generate/Check, driving the official server: llama-server -m M --host 127.0.0.1 --port P --api-key K -c 4096 -np 1 -b 256 -ub 256 -fa off -ctk f16 -ctv f16 --swa-full -cram 0 -ctxcp 0 -lzm on -fit off --no-mmproj --no-ui --no-slots --offline (CPU: add --device none --no-op-offload; Linux also needs libssl3).
Per token: POST /completion {"prompt":[ids],"n_predict":1,"n_probs":64,"cache_prompt":true,"samplers":["top_k"],"top_k":1}. Use completion_probabilities[0].top_logprobs (id, logprob) as L. A check sends one request per answer token, so it costs as much as generating.
Build order: this path first, by hour 1.5. The C++ engine replaces it on each system only if it (1) passes the golden vectors, (2) cross-checks 40 answers in both directions with R <= 0.05, (3) reaches 90% of llama-bench speed, (4) survives 1 hour of cancels and kills with less than 50 MB of memory growth.
Trigger: any gate still failing at hour 5.5 means that system ships with llama-server. If that fails too, the system gets local chat only and earns nothing. At run time: 3 crashes in 10 minutes or a failed self-test -> CPU; if it fails again -> stop earning and tell the person.

