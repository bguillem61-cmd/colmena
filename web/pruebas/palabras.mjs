// Palabras que no pueden salir en ninguna pantalla. Lista de la revisión legal y la de palabras
// técnicas que una persona corriente no entiende.

// Únicas frases en las que se admite una palabra de la lista: dicen justo lo contrario, la ley pide decir quién recibe datos, o hay que saber qué
// tarjeta hace falta para enseñar, que solo funciona con las de esa marca, y de quién son las piezas que se bajan.
const permitidas = {
  es: [/no se venden?\b/gi, /no se pueden enviar ni vender/gi, /Vultr: nos alquila el servidor/gi, /GitHub: ahí están esta página/gi, /la cuenta de GitHub donde está el código/gi, /\b(?:tarjeta(?: gráfica)?|piezas) de NVIDIA\b/gi],
  en: [/(?:it is|they are) not sold\b/gi, /cannot be sent or sold/gi, /Vultr: it rents us the server/gi, /GitHub: this page, the code/gi, /the GitHub account where the code is/gi, /\bNVIDIA (?:graphics card|card|pieces)\b/gi],
};

const comunes = [
  // empresas y plataformas
  /\b(google|openai|anthropic|claude|apple|microsoft|meta|amazon|vultr|akamai|contabo|binance|coinbase|kraken|nvidia|hugging ?face|github)\b/i,
  // jerga
  /\b(nodos?|nodes?|gateways?|epochs?|merkle|hash(es)?|tokens?|gas|ETH|qu[oó]rum|drand|wallets?|blockchain|staking|airdrops?|white ?paper|smart contracts?)\b/i,
  /\bundefined\b|\bNaN\b|\[object|\bnull\b/,
];
const lista = {
  es: [
    /\b(precios?|cotiza\w*|rentab\w*|inversi[oó]n\w*|inversores?|inversoras?|inviert\w*|inverti\w*|ganancias?|beneficios?|lucro|preventas?|ventas?|vend\w*|compra\w*|exchange|bolsa|mercado|plusval\w*|subir[aá] de valor)\b/i,
    /\bgana[rsn]? (dinero|monedas|euros)\b/i,
    /\blibro blanco\b/i,
    /\b(red )?sin dueño\b|nadie la controla|nadie puede (leerlo|congelar)|an[oó]nim\w+|cumple el rgpd|\bauditad[oa]\b|\bCNMV\b|\bIA verde\b/i,
    /tus? (puntos|monedas) se cambiar[aá]n/i,
  ],
  en: [
    /\b(prices?|profits?|invest\w*|earn\w*|gains?|sales?|sell\w*|sold|buy\w*|presale|exchanges?|listing|stock market|market)\b/i,
    /\b(ownerless|nobody controls|nobody can (read it|freeze)|anonym\w*|gdpr compliant|audited)\b/i,
  ],
};
// «exchange» como verbo es la única forma de decir «cambiar» en inglés: solo en esta frase.
permitidas.en.push(/do not promise to exchange (it|them) for anything/gi);

export function prohibidas(texto, idioma) {
  let t = texto;
  for (const p of permitidas[idioma]) t = t.replace(p, " ");
  // Direcciones, órdenes y nombres de ficheros no son frases.
  t = t.replace(/https?:\/\/\S+/g, " ").replace(/0x[0-9a-f…]+/gi, " ");
  return [...comunes, ...lista[idioma]].flatMap((r) => {
    const m = r.exec(t);
    return m ? [`«${m[0]}» en «…${t.slice(Math.max(0, m.index - 40), m.index + 40).replace(/\s+/g, " ")}…»`] : [];
  });
}
