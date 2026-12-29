"""¿En qué idioma está un texto? Por tipo de letra y por palabras muy frecuentes, sin modelos ni azar.

Solo sirve para el examen: ver si la respuesta sale en otro idioma y corregir las pruebas que piden uno.
Si el texto es corto o dudoso devuelve None, y entonces no cuenta como fallo.
"""

from __future__ import annotations

import re
from collections import Counter

_PALABRAS = {
    "es": "el la los las les tu tus de del que y en un una es por con para no se su al lo como más o pero sus le debe usando cada toda esto nada ha me si sin sobre este ya entre cuando todo esta ser son dos también fue había era muy años hasta desde está mi porque qué sólo han yo hay vez puede todos así nos ni parte tiene él uno donde bien tiempo mismo ese ahora cada e vida otro después te otros aunque esa eso hace otra gobierno tan durante siempre día tanto ella tres sí dijo sido gran país según menos",
    "ca": "el la els les de del que i en un una és per amb no es seu al com més o però seus li ha em si sense sobre aquest ja entre quan tot aquesta ser són dos també va havia era molt anys fins des està meu perquè què només han jo hi vegada pot tots així ens ni part té ell on bé temps mateix ara cada vida altre després et altres encara això fa altra tan durant sempre dia tant ella tres sí aquests aquestes dels als pels ho seva seves nostre",
    "gl": "o a os as de do da dos das que e en un unha é por con para non se seu ao como máis ou pero súa lle sen sobre este xa entre cando todo esta ser son tamén foi era moi anos ata desde está meu porque só eu hai vez pode todos así nos nin parte ten el onde ben tempo mesmo agora cada vida outro despois outros aínda isto fai outra tan durante sempre día tanto ela tres si estes estas pola polo coa co na no nos nas unhas uns",
    "pt": "o a os as de do da dos das que e em um uma é por com para não se seu ao como mais ou mas sua lhe sem sobre este já entre quando tudo esta ser são também foi era muito anos até desde está meu porque só eu há vez pode todos assim nos nem parte tem ele onde bem tempo mesmo agora cada vida outro depois outros ainda isso faz outra tão durante sempre dia tanto ela três sim você pelo pela na no nas nos uns umas à às",
    "fr": "le la les de du des que et en un une est par avec pour ne pas se son au comme plus ou mais ses lui a me si sans sur ce déjà entre quand tout cette être sont deux aussi fut avait était très ans jusqu depuis mon parce je il y fois peut tous ainsi nous ni partie elle où bien temps même maintenant chaque vie autre après autres encore cela fait dans qui vous leur aux ces ont",
    "it": "il lo la i gli le di del della che e in un una è per con non si suo al come più o ma suoi ha mi se senza su questo già tra quando tutto questa essere sono due anche fu aveva era molto anni fino da mio perché solo io vi volta può tutti così ci né parte lui dove bene tempo stesso ora ogni vita altro dopo altri ancora ciò fa altra durante sempre giorno tanto lei tre nel nella dei degli delle alla",
    "ro": "și de la în a pe cu un o este nu că care din pentru mai se sunt ca au ce fi sau dar el ea lui să prin am fost după foarte când acest această într toate sale fără dintre până doar acum fiecare viață alt cum unde bine timp noi voi lor unei unui ale al cele cel",
    "en": "the of and to in is that for it with as was on are be by this at from or have an not but they which you we his her has had one all their there been if would who so more when will no out up what about can into its than them only some could time these two may then do first any my now such like our over",
    "de": "der die das und in zu den ist von nicht mit es sich des auf für im dem ein eine als auch an werden aus er hat dass sie nach wird bei einer um am sind noch wie einem über einen so zum war haben nur oder aber vor zur bis mehr durch man sein wurde sei wir ich du ihr kann wenn unter alle sehr hier gegen",
    "nl": "de het een van en in is dat op te zijn met voor niet aan er om ook als maar dan bij door naar uit nog wel tot over worden werd heeft hebben ze zij hij je we wij ik haar hun deze dit die of geen meer al zou kunnen kan moet wat waar zo omdat",
    "sv": "och i att det som en på är av för med den till inte han var ett om men de har så från vi jag kan ska när också efter vid eller nu hon sin under där mot blir alla mycket detta skulle vara varit dig du mig sig finns bara här än",
    "da": "og i at det som en på er af for med den til ikke han var et om men de har så fra vi jeg kan skal når også efter ved eller nu hun sin under hvor mod bliver alle meget dette ville være været dig du mig sig der bare her end blev",
    "fi": "ja on ei että se hän oli ovat mutta joka mitä kun niin kuin myös sen hänen tai jos ole olla nyt vain vielä sitä siitä jotka joita minä sinä me te he tämä tämän kaikki hyvin ennen jälkeen kanssa ovat voi voit koska siis mukaan",
    "hu": "a az és hogy nem is egy ez van azt de meg csak volt már mint még ha vagy el ki mert amely aki lehet minden majd után kell olyan ezt azonban szerint között így nagyon mi ő én te ti ők ennek annak lesz lett",
    "lt": "ir yra kad į iš su ne tai kaip bet ar jis ji jie buvo apie už nuo per po prie dėl arba taip pat savo šis ši kuris kuri kurie labai tik dar jau aš tu mes jūs gali būti visi viskas kai tada",
    "pl": "i w na z do się nie że jest to o jak ale po co tak za od przez dla czy przy są ze jego jej ich był była było być tylko jako może już który która które oraz ten ta te tego tej tym lub gdy ja ty my wy oni bardzo",
    "eu": "eta da ez du bat dira ere izan zen hau hori dute zuen egin baina edo bere beste behar dago dituzte baino bai nahi zer nor non noiz nola guztiak oso gure zure haien horrek honek batzuk izango duen den dela daude gehiago egiten",
    "cy": "y yr a yn i o ac ar mae ei eu wedi bod gan am un ond fel oedd hyn hefyd sydd neu nid ddim gyda ni chi nhw hi fe roedd yw gall gallwch dim pob rhai mwy cael gwneud wrth cyn ar ôl",
    "br": "ha ar an ur ul eo ez en da gant evit war ne ket e o hag met pe emañ zo bet oa eus deus d'ar ma he hec'h o deus hon ho mat tra pep holl anezhañ int neuze goude kent",
    "sw": "ya na wa kwa ni katika la za kuwa cha hii yake ili au hiyo huo kama hawa sana pia lakini baada kabla watu wake yao zake mimi wewe sisi wao kila moja ambayo ambao hivyo tu si bila wakati sababu",
    "vi": "và của là có không cho được trong một những các với người này đã khi đến từ về để như tôi bạn ở ra cũng nhưng vì sẽ rất nhiều hơn nếu thì mà lại phải đó họ chúng ta anh em ông bà",
    "sr": "i je u da se na za su ne od sa kao to koji koja koje ali ili što bi bio bila bilo iz po do nije samo može kada sve ovo ovaj ova pre posle takođe jer mi vi oni on ona",
    "tr": "ve bir bu da de için ile çok ne gibi daha o var olarak ama ben sen biz siz onlar olan kadar sonra değil her ya mı mi en iyi şey zaman nasıl neden çünkü",
}
_LETRAS = {  # tramos de Unicode que identifican el idioma por sí solos
    "ko": r"[\uac00-\ud7af]", "ja": r"[\u3040-\u30ff]", "zh": r"[\u4e00-\u9fff]", "th": r"[\u0e00-\u0e7f]", "el": r"[\u0370-\u03ff\u1f00-\u1fff]",
    "he": r"[\u0590-\u05ff]", "bn": r"[\u0980-\u09ff]", "gu": r"[\u0a80-\u0aff]", "pa": r"[\u0a00-\u0a7f]", "ta": r"[\u0b80-\u0bff]",
    "te": r"[\u0c00-\u0c7f]", "kn": r"[\u0c80-\u0cff]", "cirílico": r"[\u0400-\u04ff]", "árabe": r"[\u0600-\u06ff]", "devanagari": r"[\u0900-\u097f]",
}
_CIR = {"ru": "и в не на что он как это по но из у за от так же для вы мы они было быть её ы э", "bg": "и на се от за да не в че са по като той тя ще или това които към със", "sr": "и је у да се на за су не од са као који која или што би из по до није", "uk": "і в не на що він як це та з у за від для ви ми вони було є її"}
_ARA = {"ar": "في من على إلى أن هذا هذه التي الذي كان مع ما لا هو هي عن أو كل بعد", "fa": "و در به از که این را با است برای آن یک خود تا بر می شود کرد هم نیز", "ur": "کے کی ہے میں اور کا سے کو نے ہیں پر یہ کہ اس ایک بھی کر تھا جو نہیں"}
_DEV = {"hi": "के है की और में से का को पर यह हैं एक ने कि लिए भी इस नहीं तो ही", "mr": "आणि आहे च्या या एक तो ते मध्ये आहेत हे ही व साठी नाही त्या होते किंवा केला तर", "ne": "र छ को मा यो छन् का एक लागि भने पनि हो गर्न हुन्छ थियो गरेको यस त्यो वा नै"}


def _pesos(d):
    d = {i: set(t.split()) for i, t in d.items()}
    veces = Counter(p for s in d.values() for p in s)
    return {i: {p: 1 / veces[p] for p in s} for i, s in d.items()}


_PESOS, _PCIR, _PARA, _PDEV = map(_pesos, (_PALABRAS, _CIR, _ARA, _DEV))


def _mejor(palabras, pesos, minimo):
    """El idioma con más palabras frecuentes propias; None si hay pocas o si dos quedan muy cerca."""
    n = Counter(palabras)
    r = sorted(((sum(k * w.get(p, 0) for p, k in n.items()), i) for i, w in pesos.items()), key=lambda x: (-x[0], x[1]))
    (a, i), (b, _) = r[0], r[1]
    return i if a >= minimo and a >= 1.15 * b else None


def detectar(texto: str) -> str | None:
    t = re.sub(r"```.*?```|https?://\S+", " ", texto, flags=re.S)
    letras = len(re.findall(r"[^\W\d_]", t))
    if letras < 8:
        return None
    r = {i: len(re.findall(p, t)) for i, p in _LETRAS.items()}
    if r["ja"] > letras * 0.1:
        return "ja"
    i = max(r, key=lambda k: r[k])
    if r[i] > letras * 0.4:
        pal = re.findall(r"[^\s\d.,;:!?¿¡()\"'«»“”]+", t)
        return _mejor(pal, {"cirílico": _PCIR, "árabe": _PARA, "devanagari": _PDEV}[i], 1) if i in ("cirílico", "árabe", "devanagari") else i
    pal = re.findall(r"[^\W\d_]+", t.lower())
    return _mejor(pal, _PESOS, 1.5) if len(pal) >= 5 else None


# Letras de alfabetos que ni el español, ni el catalán ni el inglés usan. El griego no cuenta: sale en las fórmulas.
_AJENAS = re.compile(r"[\u0400-\u1cff\u3040-\u30ff\u3400-\u9fff\uac00-\ud7af]{2,}")


def otro_alfabeto(texto: str, enunciado: str) -> bool:
    """¿Se le escapan palabras en otro alfabeto (chino, ruso, árabe…) que la pregunta no traía? Basta con dos letras seguidas."""
    return any(x not in enunciado for x in _AJENAS.findall(texto))


def otro_idioma(texto: str, esperado: str) -> bool:
    """¿Está claramente en otro idioma? Con pocas palabras o con dudas, no cuenta como fallo."""
    if re.search(r"[\u0370-\u1cff\u3040-\u9fff\uac00-\ud7af]{4,}", texto):
        return detectar(texto) not in (None, esperado)
    pal = Counter(re.findall(r"[^\W\d_]+", re.sub(r"```.*?```|https?://\S+", " ", texto, flags=re.S).lower()))
    d = detectar(texto) if sum(pal.values()) >= 12 else None
    if d in (None, esperado):
        return False
    # Solo cuentan las palabras que un idioma tiene y el otro no.
    suyas, otras = _PESOS.get(esperado, {}), _PESOS.get(d, {})
    a_favor = [k for p, k in pal.items() if p in otras and p not in suyas]
    en_contra = sum(k for p, k in pal.items() if p in suyas and p not in otras)
    return len(a_favor) >= 4 and sum(a_favor) >= 3 * en_contra
