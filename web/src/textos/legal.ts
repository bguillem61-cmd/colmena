// BORRADORES legales. No los ha revisado ningún abogado. Lo que va entre corchetes falta y la página
// lo enseña resaltado. No quitar el aviso de borrador hasta que un abogado los apruebe por escrito.

export interface Documento {
  revisado: string; // fecha ISO
  secciones: [titulo: string, parrafos: string[]][];
}

const REVISADO = "2026-12-29";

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
            "De esta página y de los ordenadores que contestan preguntas responde [EMPRESA], con NIF [NIF] y domicilio en [DIRECCIÓN].",
            "Escríbenos a [CORREO DE PRIVACIDAD]. Delegado de protección de datos: [SI LO HAY].",
            "Cualquiera puede montar otro servidor de entrada con sus propias normas. En ese caso responde quien lo lleva, y la página te lo dice antes de tu primera pregunta.",
            "Un servidor tramposo podría quitar ese aviso y leer lo que escribes. Entra solo por las direcciones del proyecto.",
          ],
        ],
        [
          "Qué datos usamos y para qué",
          [
            "Tu pregunta y la conversación: para contestarte. Viajan cifradas hasta el ordenador que contesta. Quien lo administra podría leerlas. También podría quien lleva el servidor que te enseña esta página, si la cambiara.",
            "El tamaño y la hora de tus preguntas: los servidores de entrada las llevan cerradas. Aun así ven cuánto ocupan, más o menos, y cada cuánto preguntas.",
            "Tu dirección de internet: para darte servicio y frenar abusos.",
            "Si ayudas con tu ordenador: la dirección de tu cartera, tus horas de trabajo y tus monedas. Sirven para hacer las cuentas y son públicas.",
            "Desde que aceptas ayudar o usas monedas: el programa pregunta cada minuto a los servidores por tu cartera. Así saben su dirección y la tuya de internet.",
            "Si nos escribes: tu correo y lo que nos cuentes, para responderte.",
          ],
        ],
        ["Por qué podemos hacerlo", [
          "Contestarte, llevar tus cuentas y responder a tus correos: porque nos lo pides (artículo 6.1.b del Reglamento General de Protección de Datos).",
          "Ver tu dirección de internet para frenar abusos y averías: por nuestro interés en que esto funcione y sea seguro (artículo 6.1.f). Puedes oponerte.",
          "Guardar o entregar algo que mande una ley o un juez: porque estamos obligados (artículo 6.1.c).",
        ]],
        [
          "Cuánto tiempo los guardamos",
          [
            "Las preguntas y las respuestas solo están en la memoria, como mucho hasta que llega la siguiente pregunta. La respuesta cifrada se borra a los 5 minutos.",
            "Los registros de conexión se borran a los 7 días como mucho.",
            "Los datos públicos de quien ayuda no se pueden borrar: quedan en una red pública para siempre.",
          ],
        ],
        [
          "No entrenamos con tus preguntas",
          ["Ni tus preguntas ni las respuestas se usan para entrenar o examinar la IA. Para eso solo usamos ejercicios públicos."],
        ],
        [
          "Quién más los recibe",
          [
            "Las empresas que nos alquilan los servidores: OVH (servidor en Alemania), Akamai (Suecia) y Vultr (Países Bajos). Trabajan para nosotros con el contrato de datos que traen sus condiciones.",
            "La página y el programa leen la moneda en la red pública Arbitrum One. El programa habla además con el sorteo público y con el sitio de donde baja la IA.",
            "El programa mira cada 6 horas, en esa misma red pública, si los nueve puestos han aprobado una versión nueva. Si la hay, la pide a los servidores de entrada. Si ninguno la tiene, al sitio donde se publicó.",
            "Nada de eso es nuestro, y cada servidor de entrada es de quien lo lleva. Ven tu dirección de internet, nunca tus preguntas.",
          ],
        ],
        [
          "Tus derechos",
          [
            "Puedes pedir ver, corregir o borrar tus datos. También puedes oponerte a su uso, limitarlo o llevártelos. Escribe a [CORREO DE PRIVACIDAD].",
            "No guardamos las preguntas. Por eso no podemos buscarlas ni enseñártelas después.",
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
            "Los pagos los aprueban nueve puestos. La página «Estado» dice quién lleva cada uno, si alguno es de la empresa y qué controla todavía ella.",
            "Solo se crea como pago automático por trabajo comprobado.",
            "No tiene ningún documento informativo aprobado y ninguna autoridad la ha revisado. Un abogado todavía tiene que confirmar qué pide la ley europea para una moneda así (Reglamento 2023/1114).",
          ],
        ],
        [
          "De quién es cada cosa",
          [
            "El programa y esta página son libres, con licencia Apache 2.0.",
            "El modelo de IA lo hizo otra entidad. Su nombre, su autor y su licencia aparecen debajo de cada respuesta.",
          ],
        ],
        [
          "Avisar de un fallo",
          ["Fallos de seguridad: [CORREO DE SEGURIDAD]. Contenido ilegal o dañino: usa «Avisar de un problema» o escribe a [CORREO]."],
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
            "Recibes monedas por el trabajo que se puede demostrar, después de comprobar una parte. Las de una semana llegan, como pronto, 33 días después de que acabe.",
            "El trabajo que nadie llegue a comprobar puede quedarse sin pagar. Las primeras semanas será normal.",
            "Un trabajo falso no se paga. El resto de tu trabajo de esa semana puede quedarse sin pagar.",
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
            "[COMPANY], tax number [TAX NUMBER], based at [ADDRESS], is responsible for this page and for the computers that answer questions.",
            "Write to us at [PRIVACY E-MAIL]. Data protection officer: [IF ANY].",
            "Anyone can run another entry server with its own rules. In that case its operator is responsible, and the page tells you before your first question.",
            "A dishonest server could remove that notice and read what you write. Only come in through the project's addresses.",
          ],
        ],
        [
          "What data we use and why",
          [
            "Your question and the conversation: to answer you. They travel encrypted to the computer that answers. Whoever runs it could read them. So could whoever runs the server that shows you this page, by changing it.",
            "The size and the time of your questions: the entry servers carry them closed. Even so, they see roughly how big they are and how often you ask.",
            "Your internet address: to serve you and to stop abuse.",
            "If you help with your computer: your purse address, your working hours and your coins. They are used for the accounts and they are public.",
            "Once you agree to help or use coins: the program asks the servers about your purse every minute. That tells them its address and your internet address.",
            "If you write to us: your e-mail and what you tell us, so we can reply.",
          ],
        ],
        ["Why we may do it", [
          "Answering you, keeping your accounts and replying to your e-mails: because you ask us to (Article 6.1.b of the General Data Protection Regulation).",
          "Seeing your internet address to stop abuse and faults: because of our interest in this working and being safe (Article 6.1.f). You can object.",
          "Keeping or handing over something a law or a judge demands: because we have to (Article 6.1.c).",
        ]],
        [
          "How long we keep it",
          [
            "Questions and answers are only kept in memory, at most until the next question arrives. The encrypted answer is deleted after 5 minutes.",
            "Connection records are deleted after 7 days at most.",
            "The public data of people who help cannot be deleted: it stays on a public network for ever.",
          ],
        ],
        [
          "We do not train on your questions",
          ["Neither your questions nor the answers are used to train or examine the AI. We only use public exercises for that."],
        ],
        [
          "Who else receives it",
          [
            "The companies that rent us the servers: OVH (server in Germany), Akamai (Sweden) and Vultr (the Netherlands). They work for us under the data contract that comes with their terms.",
            "This page and the program read the coin from the public network Arbitrum One. The program also talks to the public draw and to the site it downloads the AI from.",
            "Every 6 hours the program checks, on that same public network, whether the nine seats have approved a new version. If they have, it asks the entry servers for it. If none has it, the site where it was published.",
            "None of that is ours, and each entry server belongs to whoever runs it. They see your internet address, never your questions.",
          ],
        ],
        [
          "Your rights",
          [
            "You can ask to see, correct or delete your data. You can also object to its use, limit it or take it with you. Write to [PRIVACY E-MAIL].",
            "We do not keep questions. That is why we cannot look them up or show them to you later.",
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
          ["Owner: [COMPANY]. Tax number: [TAX NUMBER]. Address: [ADDRESS].", "E-mail: [E-MAIL]. Phone: [PHONE, IF ANY]. Registry details: [REGISTRY]."],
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
            "Nine seats approve the payments. The “Status” page says who holds each one, whether any belongs to the company, and what the company still controls.",
            "It is only created as automatic payment for checked work.",
            "It has no approved information document and no authority has reviewed it. A lawyer still has to confirm what European law asks of a coin like this (Regulation 2023/1114).",
          ],
        ],
        [
          "Who owns what",
          [
            "The program and this page are free software under the Apache 2.0 licence.",
            "The AI model was made by someone else. Its name, author and licence appear under every answer.",
          ],
        ],
        ["Report a fault", ["Security faults: [SECURITY E-MAIL]. Illegal or harmful content: use “Report a problem” or write to [E-MAIL]."]],
      ],
    },
    condiciones: {
      revisado: REVISADO,
      secciones: [
        [
          "To ask questions",
          [
            "You must be over 18.",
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
            "You receive coins for the work that can be proved, after part of it has been checked. Those of one week arrive, at the earliest, 33 days after it ends.",
            "Work that nobody gets to check may stay unpaid. In the first weeks this will be normal.",
            "False work is not paid. The rest of your work in that week may stay unpaid.",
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
            "The program comes as it is, without guarantees, as its licence says. We are not liable for what you lose because you lost your 12 words.",
            "None of this removes the rights the law gives you as a consumer, or our liability where the law does not allow removing it.",
          ],
        ],
        ["Changes and law", ["We will announce changes here. Spanish law applies. If you are a consumer, you can claim in the courts where you live."]],
      ],
    },
  },
};
