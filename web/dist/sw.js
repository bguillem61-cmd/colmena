// La página se abre aunque no haya conexión. Solo guarda ficheros de la propia página: nunca
// preguntas, respuestas ni nada que venga de /v1/ o /local/.
const VERSION = "7572e6b87dae2a90";
const LISTA = ["./","./assets/antes-00f73e077420.js","./assets/app-0fa89aa92de4.css","./assets/app-325203ee6be5.js","./dibujos/barrio.webp","./dibujos/candado.webp","./dibujos/casa.webp","./dibujos/celda.webp","./dibujos/examen.webp","./dibujos/moneda.webp","./dibujos/ordenador.webp","./dibujos/panal.webp","./dibujos/pregunta.webp","./hechos.json","./icono-180.png","./icono-192.png","./icono-512-lleno.png","./icono-512.png","./icono.svg","./letras/eudoxus-500.woff2","./letras/geist.woff2","./manifest.webmanifest"];
const NOMBRE = `pagina-${VERSION}`;

self.addEventListener("install", (e) => {
  e.waitUntil(caches.open(NOMBRE).then((c) => c.addAll(LISTA.map((u) => new Request(u, { cache: "reload" })))).then(() => self.skipWaiting()));
});

self.addEventListener("activate", (e) => {
  e.waitUntil(
    caches.keys()
      // Solo las de antes, que salen por orden. Las que van detrás de esta son de otra más nueva, que se ha guardado mientras esta esperaba su turno.
      .then((l) => Promise.all(l.slice(0, l.indexOf(NOMBRE)).filter((n) => n.startsWith("pagina-")).map((n) => caches.delete(n))))
      .then(() => self.clients.claim()),
  );
});

const base = new URL("./", self.location.href);

self.addEventListener("fetch", (e) => {
  const r = e.request;
  const u = new URL(r.url);
  if (r.method !== "GET" || u.origin !== base.origin || !u.pathname.startsWith(base.pathname)) return;
  const ruta = u.pathname.slice(base.pathname.length);
  if (/^(v1|local|a[1-9])\//.test(ruta)) return;
  const inicio = r.mode === "navigate" || ruta === "" || ruta === "index.html";
  if (inicio && ruta !== "" && ruta !== "index.html") return; // un instalador u otro fichero suelto
  // Si cambia uno de estos ficheros cambia la versión, y se guardan todos otra vez: salen de la copia sin pasar por la red. Si no, con un servidor que
  // acepta y no contesta, las letras y los dibujos esperaban lo suyo teniéndolos ya aquí.
  const guardado = LISTA.includes(`./${ruta}`);
  if (ruta.startsWith("assets/") || (guardado && !inicio && !ruta.endsWith(".json"))) {
    e.respondWith(caches.match(r).then((c) => c || fetch(r)));
    return;
  }
  // Lo demás, primero de la red, para tener siempre lo último; si no contesta, la copia.
  const clave = inicio ? "./" : r;
  if (!inicio && !guardado) return;
  e.respondWith(
    (async () => {
      const copia = await caches.match(clave, { cacheName: NOMBRE });
      const red = fetch(r).then(async (x) => {
        if (x.ok && !inicio) await (await caches.open(NOMBRE)).put(clave, x.clone());
        return x;
      });
      if (!copia) return red;
      red.catch(() => {});
      const tarde = new Promise((bien) => setTimeout(() => bien(copia), 3500));
      return Promise.race([red.then((x) => (x.ok ? x : copia), () => copia), tarde]);
    })(),
  );
});
