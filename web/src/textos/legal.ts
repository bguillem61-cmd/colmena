// BORRADORES legales. No los ha revisado ningún abogado. Lo que va entre corchetes falta y la página
// lo enseña resaltado. No quitar el aviso de borrador hasta que un abogado los apruebe por escrito.

export interface Documento {
  revisado: string; // fecha ISO
  secciones: [titulo: string, parrafos: string[]][];
}

const REVISADO = "2026-12-31";

/** Lo que falta por rellenar, sin repetir. Con algo aquí no se publica (construir.mjs --publicar). */
export const huecos = (): string[] => [...new Set(JSON.stringify(legal).match(/\[[^[\]{}"]+\]/g) ?? [])];

export const legal: Record<"es" | "en", Record<"privacidad" | "aviso" | "condiciones", Documento>> = {
  es: {
    privacidad: {
      revisado: REVISADO,
      secciones: [
        [
          "Quién es responsable",
          [
            "Esta página la publica [EMPRESA], con NIF [NIF] y domicilio en [DIRECCIÓN], y responde de ella.",
            "Escríbenos a [CORREO DE PRIVACIDAD]. Delegado de protección de datos: [SI LO HAY].",
            "En la red abierta no contestamos nosotros tus preguntas. Las contesta el ordenador de quien tú elijas entre la gente que se ofrece. Antes de la primera ves el nombre, el contacto y el país que ha escrito. Nadie ha comprobado que sean verdad.",
            "Tu pregunta entra por el servidor de otra persona, que la lleva cerrada. Esos servidores también enseñan esta página. Cada uno es de quien lo lleva. Si el que te la enseña no está en la lista que trae la página, te lo decimos antes de tu primera pregunta.",
            "Un servidor tramposo podría cambiar la página, quitar ese aviso y leer lo que escribes. Entra solo por direcciones de las que te fíes, o usa el programa.",
            "Un abogado tiene que confirmar todavía de qué respondemos nosotros y de qué responde cada una de esas personas.",
          ],
        ],
        [
          "Qué datos usamos y para qué",
          [
            "Tu pregunta y la conversación: para contestarte. Viajan cifradas hasta el ordenador que elijas. Quien lo lleva puede leerlas. También podría quien te enseña esta página, si la cambiara.",
            "Tu dirección de internet: la ve el servidor por el que entras, para darte servicio y frenar abusos. Ese servidor lleva la pregunta cerrada, y quien contesta no ve tu dirección. Si se pusieran de acuerdo, podrían juntar las dos cosas.",
            "Si a quien contesta solo se llega por un servidor suyo: te lo decimos antes de mandar nada, porque entonces ve las dos.",
            "Si gastas monedas para pasar antes: quien contesta ve qué cartera hace cada pregunta.",
            "El tamaño y la hora de tus preguntas: los servidores de entrada las llevan cerradas. Aun así ven cuánto ocupan, más o menos, y cada cuánto preguntas.",
            "Si ayudas con tu ordenador: la dirección de tu cartera, tus horas de trabajo y tus monedas. Si enseñas, también lo que la IA escribe al practicar en él. Sirven para hacer las cuentas y son públicos.",
            "Si te ofreces a contestar: el nombre, el contacto y el país que escribas. Son públicos, para que la gente sepa a quién pregunta.",
            "Desde que aceptas ayudar o usas monedas: el programa pregunta cada minuto a los servidores por tu cartera. Así saben su dirección y la tuya de internet.",
            "Si nos escribes: tu correo y lo que nos cuentes, para responderte.",
          ],
        ],
        ["Por qué podemos hacerlo", [
          "Enseñarte esta página y responder a tus correos: porque nos lo pides (artículo 6.1.b del Reglamento General de Protección de Datos).",
          "Ver tu dirección de internet en los servidores que llevemos nosotros: por nuestro interés en frenar abusos y averías (artículo 6.1.f). Puedes oponerte.",
          "Guardar o entregar algo que mande una ley o un juez: porque estamos obligados (artículo 6.1.c).",
          "En los ordenadores y servidores de otras personas: cada una tiene que decirte sus razones.",
        ]],
        [
          "Cuánto tiempo los guardamos",
          [
            "Las preguntas y las respuestas: el programa de la red solo las tiene en la memoria, como mucho hasta que llega la siguiente pregunta. La respuesta cifrada se borra a los 5 minutos.",
            "Eso es lo que hace el programa. Quien contesta podría haberlo cambiado para guardarlas, y nadie puede comprobarlo desde fuera.",
            "Los registros de conexión de los servidores que llevemos nosotros se borran a los 7 días como mucho. Cuánto los guardan otras personas lo decide cada una.",
            "Los datos públicos de quien ayuda no se pueden borrar: quedan en una red pública para siempre.",
          ],
        ],
        [
          "No entrenamos con tus preguntas",
          [
            "La red no enseña ni examina a la IA con tus preguntas ni con sus respuestas. Para eso solo usa ejercicios públicos.",
            "Qué hace por su cuenta quien contesta no lo controlamos. Por eso, no escribas datos personales.",
          ],
        ],
        [
          "Quién más los recibe",
          [
            "Quien contesta y quienes llevan los servidores de entrada: son otras personas, no trabajan para nosotros. Quién lleva cada servidor lo dice la página «Estado».",
            "GitHub: ahí están esta página, el código y las descargas. Ve la dirección de internet de quien entra.",
            "Vultr: nos alquila el servidor, en Madrid, con el que empieza la prueba pública de antes de la moneda. Trabaja para nosotros con el contrato de datos que traen sus condiciones. Ese servidor se apaga antes de que nazca la moneda, que nace sin ningún servidor nuestro.",
            "La página y el programa leen la moneda en la red pública Arbitrum One. El programa habla además con el sorteo público y con el sitio de donde baja la IA.",
            "El programa mira cada 6 horas, en esa misma red pública, si los nueve puestos han aprobado una versión nueva. Si la hay, la pide a los servidores de entrada. Si ninguno la tiene, al sitio donde se publicó.",
            "La red pública, el sorteo y esos sitios no son nuestros. Ven tu dirección de internet, pero no tus preguntas: no les llegan, o les llegan cerradas.",
          ],
        ],
        [
          "Tus derechos",
          [
            "Puedes pedir ver, corregir o borrar tus datos. También puedes oponerte a su uso, limitarlo o llevártelos. Escribe a [CORREO DE PRIVACIDAD].",
            "No tenemos tus preguntas. Por eso no podemos buscarlas, enseñártelas ni borrarlas. Pídeselo a quien te contestó, en el contacto que viste al elegirlo.",
            "Si crees que no lo hacemos bien, puedes reclamar ante la Agencia Española de Protección de Datos.",
          ],
        ],
        [
          "Lo que se queda en tu dispositivo",
          [
            "En la web no usamos cookies ni programas de seguimiento. Se guardan en tu dispositivo el idioma, los colores, que aceptaste el aviso y listas públicas, como la de servidores.",
            "El programa usa una sola cookie. Sirve para que nadie más de ese ordenador pueda abrir tu ventana.",
          ],
        ],
      ],
    },
    aviso: {
      revisado: REVISADO,
      secciones: [
        [
          "Quién está detrás",
          [
            "Titular: [EMPRESA]. NIF: [NIF]. Domicilio: [DIRECCIÓN].",
            "Correo: [CORREO]. Teléfono: [TELÉFONO, SI LO HAY]. Datos del registro: [REGISTRO].",
            "La empresa publica esta página y lleva la cuenta de GitHub donde está el código. En la red abierta no contesta preguntas ni lleva servidores.",
          ],
        ],
        [
          "Qué es esta página",
          [
            "Es la entrada a un proyecto de código abierto. Es su primera versión y nadie de fuera la ha revisado todavía.",
            "Las respuestas las escribe una inteligencia artificial y pueden tener errores.",
          ],
        ],
        [
          "La moneda",
          [
            "Las monedas se crean para pagar trabajo comprobado. De cada 100, 85 son para quien trabaja, 10 para la empresa y 5 para un fondo común. Las de la empresa quedan bloqueadas un año.",
            "La moneda nace cerrada: se gana, se guarda y se gasta en la IA, pero no se puede enviar a otra persona. Se abre una sola vez y para siempre.",
            "La empresa puede adelantar esa fecha avisando 7 días antes. Si no hace nada, se abre sola un año después de empezar. La página «Moneda» dice cómo está hoy.",
            "Puede que nunca valga nada. No prometemos cambiarla por dinero ni por otra cosa.",
            "Nadie de fuera ha revisado sus contratos. Si tienen un fallo, no se puede deshacer.",
            "Los pagos no los hace la empresa. Los aprueban nueve puestos, que salen de un sorteo entre quienes ya han enseñado a la IA. La página «Estado» dice quién lleva cada uno, si alguno es de la empresa y qué controla todavía ella.",
            "Solo se crea como pago automático por trabajo comprobado.",
            "No tiene ningún documento informativo aprobado y ninguna autoridad la ha revisado. Un abogado todavía tiene que confirmar qué pide la ley europea para una moneda así (Reglamento 2023/1114).",
          ],
        ],
        [
          "De quién es cada cosa",
          [
            "El programa y esta página son libres, con licencia Apache 2.0.",
            "El modelo de IA lo hizo otra entidad, y la red puede pasar a usar otro. Su nombre, su autor y su licencia aparecen debajo de cada respuesta. Qué IA usa de verdad quien contesta no lo puede comprobar nadie.",
          ],
        ],
        [
          "Avisar de un fallo",
          [
            "Fallos de seguridad: [CORREO DE SEGURIDAD].",
            "Contenido ilegal o dañino en una respuesta: usa «Avisar de un problema», que prepara un correo para quien te contestó. También puedes escribirnos a [CORREO].",
          ],
        ],
      ],
    },
    condiciones: {
      revisado: REVISADO,
      secciones: [
        [
          "Para preguntar",
          [
            "Debes ser mayor de 18 años.",
            "Te contesta el ordenador de otra persona, que eliges tú. Puede leer tu pregunta. No comprobamos quién es, qué IA usa ni qué hace con lo que lee.",
            "No escribas datos personales, ni tuyos ni de otras personas.",
            "No la uses para hacer daño, engañar o romper la ley.",
            "La IA se equivoca. No tomes con ella decisiones de salud, legales o de dinero.",
            "Si publicas un texto suyo, di que lo escribió una IA.",
          ],
        ],
        [
          "Para ayudar con tu ordenador",
          [
            "Debes ser mayor de 18 años y poder decidir sobre ese ordenador. No lo instales en el trabajo sin permiso.",
            "Gasta luz e internet por tu cuenta. Puedes parar y quitarlo cuando quieras.",
            "Recibes monedas por el trabajo que se puede demostrar, después de comprobar una parte. No te las da la empresa: las crea el contrato cuando los nueve puestos aprueban las cuentas. Las de una semana llegan, como pronto, 33 días después de que acabe.",
            "El trabajo que nadie llegue a comprobar puede quedarse sin pagar. Las primeras semanas será normal.",
            "Un trabajo falso no se paga. El resto de tu trabajo de esa semana puede quedarse sin pagar.",
            "Si te ofreces a contestar preguntas, respondes tú de lo que hagas con ellas. No las guardes ni las enseñes. La ley de tu país puede pedirte más: pregunta a un abogado.",
          ],
        ],
        [
          "Sobre las monedas",
          [
            "Puede que nunca valgan nada. No prometemos cambiarlas por dinero ni por otra cosa. Cómo funcionan está en el aviso legal.",
            "Dependen de 12 palabras que solo tienes tú. Si las pierdes, nadie puede devolverte las monedas.",
            "Gastarlas solo hace que tus preguntas pasen antes. Lo gastado no se devuelve.",
            "Un pago ya hecho no se puede deshacer, tampoco si hubo un error.",
            "Ayudar no tiene contrato ni permanencia: puedes dejarlo cuando quieras, sin dar motivos y sin pagar nada.",
            "Puede que tengas que declarar las monedas que ganes. Pregunta a quien te lleve los impuestos.",
          ],
        ],
        [
          "Lo que no prometemos",
          [
            "Es la primera versión y puede fallar, pararse o cambiar. Nadie de fuera ha revisado el programa.",
            "La red la mueven los ordenadores de otras personas. No prometemos que siempre haya alguien que conteste, ni lo que hagan esas personas.",
            "El programa se da tal cual, sin garantías, como dice su licencia. No respondemos de lo que pierdas por haber perdido tus 12 palabras.",
            "Nada de esto quita los derechos que la ley te da como persona consumidora, ni nuestra responsabilidad cuando la ley no deja quitarla.",
          ],
        ],
        ["Cambios y ley", ["Avisaremos aquí de los cambios. Se aplica la ley española. Si eres una persona consumidora, puedes reclamar en los tribunales de donde vives."]],
      ],
    },
  },
  en: {
    privacidad: {
      revisado: REVISADO,
      secciones: [
        [
          "Who is responsible",
          [
            "[COMPANY], tax number [TAX NUMBER], based at [ADDRESS], publishes this page and is responsible for it.",
            "Write to us at [PRIVACY E-MAIL]. Data protection officer: [IF ANY].",
            "In the open network we do not answer your questions. They are answered by the computer of whoever you choose among the people who offer to. Before the first one you see the name, the contact and the country they wrote. Nobody has checked that they are true.",
            "Your question comes in through another person's server, which carries it closed. Those servers also show this page. Each one belongs to whoever runs it. If the one showing it to you is not on the list that comes with the page, we tell you before your first question.",
            "A dishonest server could change the page, remove that notice and read what you write. Only come in through addresses you trust, or use the program.",
            "A lawyer still has to confirm what we are responsible for and what each of those people is responsible for.",
          ],
        ],
        [
          "What data we use and why",
          [
            "Your question and the conversation: to answer you. They travel encrypted to the computer you choose. Whoever runs it can read them. So could whoever shows you this page, by changing it.",
            "Your internet address: the server you come in through sees it, to serve you and to stop abuse. That server carries the question closed, and whoever answers does not see your address. If they worked together, they could join the two.",
            "If whoever answers can only be reached through their own server: we tell you before sending anything, because then they see both.",
            "If you spend coins to go first: whoever answers sees which purse asks each question.",
            "The size and the time of your questions: the entry servers carry them closed. Even so, they see roughly how big they are and how often you ask.",
            "If you help with your computer: your purse address, your working hours and your coins. If you teach, also what the AI writes while it practises there. They are used for the accounts and they are public.",
            "If you offer to answer: the name, the contact and the country you write. They are public, so that people know who they are asking.",
            "Once you agree to help or use coins: the program asks the servers about your purse every minute. That tells them its address and your internet address.",
            "If you write to us: your e-mail and what you tell us, so we can reply.",
          ],
        ],
        ["Why we may do it", [
          "Showing you this page and replying to your e-mails: because you ask us to (Article 6.1.b of the General Data Protection Regulation).",
          "Seeing your internet address on the servers we run: because of our interest in stopping abuse and faults (Article 6.1.f). You can object.",
          "Keeping or handing over something a law or a judge demands: because we have to (Article 6.1.c).",
          "On other people's computers and servers: each of them has to tell you their reasons.",
        ]],
        [
          "How long we keep it",
          [
            "Questions and answers: the network's program only keeps them in memory, at most until the next question arrives. The encrypted answer is deleted after 5 minutes.",
            "That is what the program does. Whoever answers could have changed it to keep them, and nobody can check that from outside.",
            "Connection records on the servers we run are deleted after 7 days at most. How long other people keep theirs is up to each of them.",
            "The public data of people who help cannot be deleted: it stays on a public network for ever.",
          ],
        ],
        [
          "We do not train on your questions",
          [
            "The network does not teach or examine the AI with your questions or with its answers. It only uses public exercises for that.",
            "We do not control what whoever answers does on their own. That is why you should not write personal data.",
          ],
        ],
        [
          "Who else receives it",
          [
            "Whoever answers and whoever runs the entry servers: they are other people and do not work for us. The “Status” page says who runs each server.",
            "GitHub: this page, the code and the downloads are there. It sees the internet address of whoever visits.",
            "Vultr: it rents us the server, in Madrid, on which the public test before the coin starts. It works for us under the data contract that comes with its terms. That server is switched off before the coin is born, and the coin is born without any server of ours.",
            "This page and the program read the coin from the public network Arbitrum One. The program also talks to the public draw and to the site it downloads the AI from.",
            "Every 6 hours the program checks, on that same public network, whether the nine seats have approved a new version. If they have, it asks the entry servers for it. If none has it, the site where it was published.",
            "The public network, the draw and those sites are not ours. They see your internet address, but not your questions: they never get them, or they get them closed.",
          ],
        ],
        [
          "Your rights",
          [
            "You can ask to see, correct or delete your data. You can also object to its use, limit it or take it with you. Write to [PRIVACY E-MAIL].",
            "We do not have your questions. That is why we cannot look them up, show them to you or delete them. Ask whoever answered you, at the contact you saw when you chose them.",
            "If you think we are doing it wrong, you can complain to the Spanish Data Protection Agency.",
          ],
        ],
        [
          "What stays on your device",
          [
            "On the web we use no cookies and no tracking. Your device stores the language, the colours, that you accepted the notice and public lists, such as the list of servers.",
            "The program uses a single cookie. It stops anyone else on that computer from opening your window.",
          ],
        ],
      ],
    },
    aviso: {
      revisado: REVISADO,
      secciones: [
        [
          "Who is behind this",
          ["Owner: [COMPANY]. Tax number: [TAX NUMBER]. Address: [ADDRESS].", "E-mail: [E-MAIL]. Phone: [PHONE, IF ANY]. Registry details: [REGISTRY].",
            "The company publishes this page and runs the GitHub account where the code is. In the open network it does not answer questions or run servers."],
        ],
        [
          "What this page is",
          [
            "It is the way in to an open-source project. This is its first version and nobody from outside has reviewed it yet.",
            "An artificial intelligence writes the answers, and they can contain mistakes.",
          ],
        ],
        [
          "The coin",
          [
            "Coins are created to pay for checked work. Of every 100, 85 go to whoever works, 10 to the company and 5 to a common fund. The company's stay locked for a year.",
            "The coin starts closed: you can get it, keep it and spend it on the AI, but it cannot be sent to another person. It opens only once and for ever.",
            "The company can bring that date forward with 7 days of notice. If it does nothing, the coin opens on its own one year after the start. The “Coin” page says how it is today.",
            "It may never be worth anything. We do not promise to exchange it for anything, money included.",
            "Nobody from outside has reviewed its contracts. If they have a fault, it cannot be undone.",
            "The company does not make the payments. Nine seats approve them, drawn by lot among people who have already taught the AI. The “Status” page says who holds each one, whether any belongs to the company, and what the company still controls.",
            "It is only created as automatic payment for checked work.",
            "It has no approved information document and no authority has reviewed it. A lawyer still has to confirm what European law asks of a coin like this (Regulation 2023/1114).",
          ],
        ],
        [
          "Who owns what",
          [
            "The program and this page are free software under the Apache 2.0 licence.",
            "The AI model was made by someone else, and the network may move to another one. Its name, author and licence appear under every answer. Nobody can check which AI whoever answers really uses.",
          ],
        ],
        ["Report a fault", [
          "Security faults: [SECURITY E-MAIL].",
          "Illegal or harmful content in an answer: use “Report a problem”, which prepares an e-mail to whoever answered you. You can also write to us at [E-MAIL].",
        ]],
      ],
    },
    condiciones: {
      revisado: REVISADO,
      secciones: [
        [
          "To ask questions",
          [
            "You must be over 18.",
            "Another person's computer answers you, and you choose whose. They can read your question. We do not check who they are, which AI they use or what they do with what they read.",
            "Do not write personal data, yours or anyone else's.",
            "Do not use it to cause harm, deceive or break the law.",
            "The AI makes mistakes. Do not use it to make health, legal or money decisions.",
            "If you publish a text it wrote, say that an AI wrote it.",
          ],
        ],
        [
          "To help with your computer",
          [
            "You must be over 18 and be allowed to decide about that computer. Do not install it at work without permission.",
            "It uses your electricity and your internet. You can stop it and remove it whenever you want.",
            "You receive coins for the work that can be proved, after part of it has been checked. The company does not give them to you: the contract creates them when the nine seats approve the accounts. Those of one week arrive, at the earliest, 33 days after it ends.",
            "Work that nobody gets to check may stay unpaid. In the first weeks this will be normal.",
            "False work is not paid. The rest of your work in that week may stay unpaid.",
            "If you offer to answer questions, you are responsible for what you do with them. Do not keep them or show them to anyone. The law of your country may ask more of you: ask a lawyer.",
          ],
        ],
        [
          "About the coins",
          [
            "They may never be worth anything. We do not promise to exchange them for anything, money included. The legal notice says how they work.",
            "They depend on 12 words that only you have. If you lose them, nobody can give you the coins back.",
            "Spending them only makes your questions go first. What is spent is not given back.",
            "A payment that has been made cannot be undone, not even if there was a mistake.",
            "Helping has no contract and no minimum time: you can stop whenever you want, without giving reasons and without paying anything.",
            "You may have to declare the coins you receive. Ask whoever does your taxes.",
          ],
        ],
        [
          "What we do not promise",
          [
            "This is the first version. It can fail, stop or change. Nobody from outside has reviewed the program.",
            "Other people's computers run the network. We do not promise that there will always be someone to answer, or what those people do.",
            "The program comes as it is, without guarantees, as its licence says. We are not liable for what you lose because you lost your 12 words.",
            "None of this removes the rights the law gives you as a consumer, or our liability where the law does not allow removing it.",
          ],
        ],
        ["Changes and law", ["We will announce changes here. Spanish law applies. If you are a consumer, you can claim in the courts where you live."]],
      ],
    },
  },
};
