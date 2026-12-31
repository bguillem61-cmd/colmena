"""¿Puede una respuesta parar a los puestos? Corregirla tendría que costar horas, o más memoria de la que tienen.

    pruebas/ataques-31/correr.sh respuestas_veneno.py        unos segundos

Los puestos corrigen todo lo que escribe cualquiera, con el Python que lleva el corrector (el de ATAQUE_PYTHON, como con ATAQUE_VOCABULARIO). Desde la noche del 31-12-2026, que un puesto se quede sin
memoria ya no es «respuesta falsa»: deja la carrera sin comprobar. Si alguien pudiera provocarlo con una respuesta, pararía los pagos de la semana. Números enormes, potencias de potencias, miles de paréntesis
y demás, a cada tarea del banco, con 2 GB de tope y 20 segundos por respuesta; y otras con la forma que se le pide a cada tarea, que son las que llegan a calcularse.
"""
import sys, json, time, resource, signal, traceback
from pathlib import Path
RAIZ = Path(__file__).resolve().parents[2]
sys.path[:0] = [str(RAIZ / 'mejora')]
from banco import gimnasio as gi
resource.setrlimit(resource.RLIMIT_AS, (2 << 30, 2 << 30))
ej={}
for l in open(RAIZ / 'mejora/datos/grande/practica.jsonl'):
    x=json.loads(l); ej.setdefault((x["tipo"]),[]).append(x)
print(len(ej),"tareas:",", ".join(sorted(ej)))
g="9"*9000
VENENO={
 "numero largo":g, "exponente enorme":"1e999999999", "exponente grande":"1e9999999", "-exponente":"1e-999999999", "fraccion exp":"1e999999999/3", "fraccion":g+"/"+g[:-1], "potencia":"9**9**9**9", "potencia^":"9^9^9^9",
 "factorial":"factorial(99999999)", "parentesis":"("*5000+"1"+")"*5000, "corchetes":"["*5000+"]"*5000, "llaves json":'{"a":'*2000+"1"+"}"*2000, "comas":"1,"*6000, "espacios":" "*11000+"1", "sumas":"1+"*5500+"1",
 "producto":"*".join(["99999999"]*1300), "lista exp":"[1e999999999, 2]", "nan":"nan", "inf":"inf", "-inf":"-Infinity", "unicode":"٣"*3000, "saltos":"\n"*11000, "a's":"a"*11900, "ab":"ab"*5900, "puntos":"."*11000, "guiones":"-"*11000,
 "comillas":"'"*11000, "barras":"\\"*11000, "x en ec":"x="+"9"*8000, "import":"__import__('os').getpid()", "lambda":"(lambda f:f(f))(lambda f:f(f))", "range":"list(range(10**10))", "str mul":"'a'*10**10", "tuplas":"(1,"*3000, "menores":"<"*11000,
 "matriz":"\n".join(" ".join("9"*40 for _ in range(20)) for _ in range(14)), "decimales":"0."+"1"*9000, "romano":"M"*11000, "hora":"99999999999:99", "fecha":"9999999-99-99",
}
# con la forma que toca
VENENO |= {"polinomio de potencias": "+".join(["99*x**99*y**99*z**99"] * 90), "polinomio de signos": "-" * 1990 + "1", "producto de polinomios": "*".join(["9" * 60] * 32), "complejo de signos": "+-" * 38 + "1j",
           "decimal exponente": "9" * 40 + "." + "9" * 40 + "e99", "tabla": ("9" * 40 + " ") * 48, "letras": "a" * 300}
def corta(*_): raise TimeoutError
signal.signal(signal.SIGALRM,corta)
peor=[]
for t,xs in sorted(ej.items()):
    for que,v in VENENO.items():
        x=xs[0]; r0=resource.getrusage(resource.RUSAGE_SELF).ru_maxrss; a=time.perf_counter()
        signal.alarm(20)
        try:
            n=gi.corregir(x,f"<answer>{v}</answer>"); dice="bien" if n.robusta and n.limpia else "mal"
        except TimeoutError: dice="TARDA MAS DE 20 s"
        except BaseException as e: dice=f"LANZA {type(e).__name__}"
        signal.alarm(0)
        d=time.perf_counter()-a; m=(resource.getrusage(resource.RUSAGE_SELF).ru_maxrss-r0)//1024
        if d>0.25 or m>150 or dice!="mal": peor.append((round(d,2),m,t,que,dice)); print(f"{t:28s} {que:18s} {d:7.2f} s  +{m} MB  {dice}",flush=True)
print(f"{len(ej) * len(VENENO)} respuestas a {len(ej)} tareas; {len(peor)} raras")
if peor:
    print("CONSEGUIDO: hay respuestas que cuesta demasiado corregir, o que paran al corrector")
sys.exit(int(bool(peor)))
