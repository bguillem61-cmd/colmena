"""Los dibujos en 3D de la página, hechos con Blender y Cycles: canto fino, fondo de cristal oscuro y símbolos lila.

   python3 dibujos-cristal.py [NOMBRE…]     los rehace en publico/dibujos, recortados y en webp (necesita blender y Pillow; unos minutos cada uno, y el barrio, un cuarto de hora)

   NOMBRE: panal, celda, pregunta, examen, ordenador, moneda, candado, barrio, casa. Todo lo que se ve se dibuja aquí: no hay ficheros de nadie.
   El planeta no sale de aquí, sino de src/planeta.ts (dibujos.mjs)."""
import math, os, subprocess, sys, tempfile

# Lo que mide cada uno al hacerlo (de ancho) y en la página (el lado mayor). Encogerlo tapa el grano: el barrio, que se enseña más grande, se hace al doble.
TODOS = {"moneda": (1150, 760), "pregunta": (1250, 760), "examen": (1120, 760), "ordenador": (1250, 760), "panal": (1300, 900), "candado": (780, 760), "celda": (700, 420), "barrio": (3000, 1160), "casa": (1150, 760)}
try:
    import bpy
    from mathutils import Matrix, Vector
except ImportError: # fuera de Blender: lo llama, recorta lo que sobra y guarda el webp
    from PIL import Image
    aqui = os.path.dirname(os.path.abspath(__file__))
    with tempfile.TemporaryDirectory() as d:
        for n in sys.argv[1:] or TODOS:
            ancho, lado = TODOS[n]; f = os.path.join(d, n + ".png")
            subprocess.run(["blender", "-b", "-P", os.path.abspath(__file__), "--", n, f, str(ancho)], check=True, stdout=subprocess.DEVNULL)
            i = Image.open(f).convert("RGBA"); i = i.crop(i.getchannel("A").point(lambda a: 255 if a > 6 else 0).getbbox()); k = lado / max(i.size)
            i.convert("RGBa").resize((round(i.width * k), round(i.height * k)), Image.LANCZOS).convert("RGBA").save(os.path.join(aqui, "publico/dibujos", n + ".webp"), quality=88, method=6, alpha_quality=96)
            print(n, "hecho")
    sys.exit()

CUAL, SALE, ANCHO = sys.argv[sys.argv.index("--") + 1:][:3]; ANCHO = int(ANCHO)
bpy.ops.wm.read_factory_settings(use_empty=True)
E = bpy.context.scene
lin = lambda h: tuple(((c / 255) / 12.92 if c / 255 <= 0.04045 else ((c / 255 + 0.055) / 1.055) ** 2.4) for c in bytes.fromhex(h)) + (1,)

# --- materiales ---
def material(nombre, color, **k):
    m = bpy.data.materials.new(nombre); m.use_nodes = True; b = m.node_tree.nodes["Principled BSDF"]
    b.inputs["Base Color"].default_value = lin(color)
    for n, v in k.items(): b.inputs[n.replace("_", " ")].default_value = lin(v) if isinstance(v, str) else v
    return m
canto = material("canto", "6335a4", Metallic=.3, Roughness=.34, Coat_Weight=.5, Coat_Roughness=.2)
cantoClaro = material("cantoClaro", "6f40b2", Metallic=.3, Roughness=.34, Coat_Weight=.5, Coat_Roughness=.2)
pared = material("pared", "8a1fd0", Metallic=.6, Roughness=.14, Coat_Weight=1.0, Coat_Roughness=.04)
fondo = material("fondo", "3f0866", Metallic=.35, Roughness=.3, Coat_Weight=1.0, Coat_Roughness=.05, Coat_IOR=2.1)
fondoNoche = material("fondoNoche", "220a3c", Metallic=.2, Roughness=.35, Coat_Weight=1.0, Coat_Roughness=.05, Coat_IOR=1.9)
plancha = material("plancha", "220a3c", Metallic=.1, Roughness=.5, Coat_Weight=.6, Coat_Roughness=.4) # las pantallas: lisas, sin reflejar lo que tienen delante
estria = material("estria", "9a68dc", Metallic=.25, Roughness=.36, Coat_Weight=.4, Coat_Roughness=.2)
lila = material("lila", "e9dffa", Roughness=.42, Coat_Weight=.25, Coat_Roughness=.3, Subsurface_Weight=.0)
tinta = material("tinta", "2a0761", Roughness=.35, Coat_Weight=.6)

def brilla(nombre, color, fuerza):
    m = bpy.data.materials.new(nombre); m.use_nodes = True; N, L = m.node_tree.nodes, m.node_tree.links; N.clear(); e, o = N.new("ShaderNodeEmission"), N.new("ShaderNodeOutputMaterial")
    e.inputs[0].default_value = lin(color); e.inputs[1].default_value = fuerza; L.new(e.outputs[0], o.inputs[0]); return m

# --- formas: contornos planos que se levantan y se redondean ---
def bez(a, b, c, n=10): return [((1-t)**2*a[0]+2*(1-t)*t*b[0]+t*t*c[0], (1-t)**2*a[1]+2*(1-t)*t*b[1]+t*t*c[1]) for t in [i/n for i in range(n+1)]]
def redondo(P, q, n=10):
    """Un polígono con las esquinas redondeadas: q es lo que se come de cada lado."""
    S, N = [], len(P)
    for i in range(N):
        a, b, c = Vector(P[i-1]), Vector(P[i]), Vector(P[(i+1) % N])
        k1, k2 = min(q/(a-b).length, .5), min(q/(c-b).length, .5)
        S += bez(tuple(b+(a-b)*k1), tuple(b), tuple(b+(c-b)*k2), n)
    return S
def hexa(R, q): return redondo([(R*math.cos(math.pi/6+i*math.pi/3), R*math.sin(math.pi/6+i*math.pi/3)) for i in range(6)], q*R, 14)
def rect(x, y, w, h, q): return redondo([(x, y), (x+w, y), (x+w, y+h), (x, y+h)], q, 10)
def alza(contornos, d, b, mat, z=0., padre=None, escala=1.):
    c = bpy.data.curves.new("c", "CURVE"); c.dimensions = "2D"; c.fill_mode = "BOTH"; c.extrude = d/2; c.bevel_depth = b; c.bevel_resolution = 6; c.offset = -b*.0
    for P in contornos:
        s = c.splines.new("POLY"); s.points.add(len(P)-1); s.use_cyclic_u = True
        for p, (x, y) in zip(s.points, P): p.co = (x, y, 0, 1)
    o = bpy.data.objects.new("o", c); o.data.materials.append(mat); E.collection.objects.link(o); o.location = (0, 0, z+d/2); o.scale = (escala, escala, 1); o.parent = padre
    return o
def malla(nombre, V, C, mat, padre=None, suave=True):
    m = bpy.data.meshes.new(nombre); m.from_pydata(V, [], C); m.update(); o = bpy.data.objects.new(nombre, m); m.materials.append(mat); E.collection.objects.link(o); o.parent = padre
    if suave:
        for p in m.polygons: p.use_smooth = True
    return o
def disco(P, z, alto, mat, padre=None, aros=26):
    """Una superficie con ese contorno, abombada: alto en el centro. Da los reflejos curvos del cristal."""
    V, C, n, r2 = [(0, 0, z+alto)], [], len(P), max(x*x+y*y for x, y in P)
    for k in range(1, aros+1):
        t = k/aros; V += [(x*t, y*t, z+alto*(1-t*t*(x*x+y*y)/r2)) for x, y in P] # una esfera: sin aristas en las esquinas
    C += [(0, 1+i, 1+(i+1) % n) for i in range(n)]
    for k in range(aros-1):
        a, b = 1+k*n, 1+(k+1)*n; C += [(a+i, b+i, b+(i+1) % n, a+(i+1) % n) for i in range(n)]
    return malla("disco", V, C, mat, padre)
def embudo(P, Q, z0, z1, mat, padre=None):
    """La pared de dentro, del canto al fondo."""
    n, V = len(P), [(x, y, z1) for x, y in P]+[(x, y, z0) for x, y in Q]
    return malla("pared", V, [(i, (i+1) % n, n+(i+1) % n, n+i) for i in range(n)], mat, padre)
def grupo(x=0, y=0, z=0, rx=0, ry=0, rz=0, padre=None, k=1):
    o = bpy.data.objects.new("g", None); E.collection.objects.link(o); o.parent = padre
    o.matrix_local = Matrix.Translation((x, y, z)) @ Matrix.Rotation(rx, 4, "X") @ Matrix.Rotation(ry, 4, "Y") @ Matrix.Rotation(rz, 4, "Z") @ Matrix.Scale(k, 4); return o

def celda(R, g=.13, d=.5, aro=canto, suelo=fondo, padre=None, **k):
    """Una celda: canto fino, pared brillante y fondo de cristal oscuro, abombado. Devuelve el grupo y la altura a la que va el símbolo."""
    G = grupo(padre=padre, **k); b = .035*R
    alza([hexa(R-b, .2), hexa(R*(1-g)+b, .18)], d-2*b, b, aro, b, G)
    zf = d*.54
    embudo(hexa(R*(1-g)+.01*R, .18), hexa(R*(1-g)*.93, .18), zf, d-b*.6, pared, G)
    disco(hexa(R*(1-g)*.935, .18), zf, .085*R, suelo, G)
    return G, zf+.07*R
def pon(G, contornos, k, z, d, b): return alza(contornos, d, b, lila, z, G, k)

visto = [[(-.55, .02), (-.36, .2), (-.13, -.04), (.4, .5), (.58, .31), (-.13, -.42)]]
visto = [redondo(visto[0], .07, 6)]
def _bocadillo():
    P = [p for p in rect(-.64, -.34, 1.28, .94, .24)]; i = 11 # después de la primera esquina, abajo a la izquierda, sale el pico
    return [P[:i]+[(-.36, -.34), (-.37, -.66), (-.345, -.69), (-.31, -.68), (.06, -.34)]+P[i:]]
bocadillo = _bocadillo()
pantalla = [rect(-.64, -.22, 1.28, .88, .12), rect(-.49, -.07, .98, .58, .05)]; pie = [rect(-.1, -.44, .2, .26, .02)]; peana = [rect(-.36, -.58, .72, .15, .06)]
anillo = [hexa(.66, .2), hexa(.43, .18)]
punto = lambda x, y, r: [[(x+r*math.cos(a*math.pi/16), y+r*math.sin(a*math.pi/16)) for a in range(32)]]
def chispa(R=.68, q=.1):
    P = []
    for a, b in (((0, R), (R, 0)), ((R, 0), (0, -R)), ((0, -R), (-R, 0)), ((-R, 0), (0, R))):
        s = (1 if a[0]+b[0] > 0 else -1, 1 if a[1]+b[1] > 0 else -1); P += bez(a, (q*s[0], q*s[1]), b, 18)[:-1]
    return [P]
def simbolo(G, cual, k, z, d=.11, b=.026):
    if cual == "ordenador": [pon(G, c, k, z, d, b) for c in (pantalla, pie, peana)]
    elif cual == "bocadillo":
        pon(G, bocadillo, k, z, d, b)
        for x in (-.34, 0, .34): alza(punto(x*k, .13*k, .1*k), .012, .004, tinta, z+d+b*1.2, G)
    else: pon(G, {"visto": visto, "anillo": anillo, "chispa": chispa()}[cual], k, z, d, b)

M = grupo()
if CUAL == "celda":
    c, z = celda(1.9, d=.8, padre=M); simbolo(c, "anillo", 1.36, z, .15, .036); M.matrix_local = Matrix.Rotation(-.32, 4, "X") @ Matrix.Rotation(.5, 4, "Y") @ Matrix.Rotation(.05, 4, "Z")
elif CUAL == "pregunta":
    c, z = celda(1.75, d=.75, aro=cantoClaro, padre=M); simbolo(c, "bocadillo", 1.2, z, .16, .04)
    k, z = celda(.9, d=.42, padre=M, x=1.72, y=-1.42, z=.75, rx=.05, ry=-.16, rz=.06); simbolo(k, "chispa", .66, z, .09, .022)
    M.matrix_local = Matrix.Rotation(-.2, 4, "X") @ Matrix.Rotation(.46, 4, "Y") @ Matrix.Rotation(.05, 4, "Z")
elif CUAL == "panal":
    c, z = celda(1.62, d=.7, aro=cantoClaro, padre=M, z=.24); simbolo(c, "bocadillo", 1.1, z, .15, .036)
    for i, q in enumerate(("ordenador", "visto", "chispa", "ordenador", "anillo", "visto")):
        a = i*math.pi/3; g, z = celda(1.12, d=.46, padre=M, suelo=fondoNoche if i % 2 else fondo, x=2.5*math.cos(a), y=2.5*math.sin(a), z=(.1, -.16, .2, -.1, .14, -.2)[i]); simbolo(g, q, .84, z, .1, .024)
    M.matrix_local = Matrix.Rotation(-.34, 4, "X") @ Matrix.Rotation(.42, 4, "Y") @ Matrix.Rotation(.1, 4, "Z")
elif CUAL == "moneda":
    def moneda(R, **k):
        d = .44*R; b = .024*R; G = grupo(padre=M, **k); g = .11
        # Dos aros, delante y detrás, y entre ellos la banda estriada, un poco metida: así la silueta queda limpia.
        alza([hexa(R-b, .2), hexa(R*(1-g)+b, .18)], .1*d, b, cantoClaro, d-.1*d-b, G); alza([hexa(R-b, .2)], .1*d, b, cantoClaro, b, G)
        zf = d*.66; embudo(hexa(R*(1-g)+.01*R, .18), hexa(R*(1-g)*.93, .18), zf, d-b*.6, pared, G); disco(hexa(R*(1-g)*.935, .18), zf, .085*R, fondo, G); z = zf+.07*R
        # El canto, estriado: el mismo contorno, con una onda fina y pareja por todo su largo.
        P = hexa(R*.965, .2); L = [0.]
        for i in range(len(P)): L.append(L[-1]+math.dist(P[i], P[(i+1) % len(P)]))
        N, T, F = 1680, 168 if R > 1 else 108, []
        j = 0
        for i in range(N):
            s = L[-1]*i/N
            while L[j+1] < s: j += 1
            a, b = Vector(P[j]), Vector(P[(j+1) % len(P)]); u = (s-L[j])/max(L[j+1]-L[j], 1e-9); p = a+(b-a)*u; n = Vector(((b-a).y, -(b-a).x)).normalized()
            F.append(p+n*(.03*R*(.5+.5*math.cos(2*math.pi*T*i/N))))
        V = [(p.x, p.y, z_) for z_ in (d*.1, d*.9) for p in F]; malla("estrias", V, [(i, (i+1) % N, N+(i+1) % N, N+i) for i in range(N)], estria, G, True)
        simbolo(G, "anillo", R*.76, z, .085*R, .02*R); return G
    moneda(1.9); moneda(.84, x=2.1, y=-1.35, z=1.1, rx=.1, ry=-.25, rz=.1); moneda(.62, x=-2.0, y=1.6, z=-.5, rx=-.1, ry=.4, rz=-.2)
    M.matrix_local = Matrix.Rotation(-.2, 4, "X") @ Matrix.Rotation(-.62, 4, "Y") @ Matrix.Rotation(.06, 4, "Z")
elif CUAL == "ordenador":
    R = lambda w, h, q: rect(-w/2, -h/2, w, h, q)
    alza([R(4.86, 3.16, .26), R(4.44, 2.74, .14)], .36, .06, cantoClaro, .05, M); alza([R(4.5, 2.8, .1)], .1, .02, plancha, .08, M) 
    c, z = celda(.96, d=.32, padre=M, z=.24); simbolo(c, "visto", .82, z, .09, .022)
    for x, y, m in ((-1.62, .52, fondo), (1.62, -.52, fondo), (-1.62, -.52, fondoNoche), (1.62, .52, fondoNoche)): celda(.45, g=.16, d=.2, suelo=m, padre=M, x=x, y=y, z=.24)
    alza([R(.8, .95, .05)], .18, .04, canto, .04, M).location.y = -2.0
    b = alza([R(2.2, .3, .14)], 1.0, .05, cantoClaro, -.4, M); b.location.y = -2.5
    M.matrix_local = Matrix.Rotation(-.12, 4, "X") @ Matrix.Rotation(.5, 4, "Y") @ Matrix.Rotation(.02, 4, "Z")
elif CUAL == "examen":
    alza([rect(-1.8, -2.3, 3.6, 4.6, .32), rect(-1.56, -2.06, 3.12, 4.12, .18)], .36, .06, cantoClaro, .05, M); alza([rect(-1.6, -2.1, 3.2, 4.2, .12)], .1, .02, plancha, .08, M)
    for i, y in enumerate((1.25, .25, -.75)):
        o = alza(visto, .07, .022, lila, .2, M, .66); o.location.x = -.95; o.location.y = y
        w = (1.5, 1.15, .9)[i]; alza([rect(-.35, y-.08, w, .2, .1)], .05, .02, canto, .2, M)
    s, z = celda(1.18, d=.5, aro=cantoClaro, padre=M, x=1.25, y=-1.55, z=.75, rx=.04, ry=-.1, rz=.05); simbolo(s, "visto", 1.02, z, .13, .03)
    M.matrix_local = Matrix.Rotation(-.16, 4, "X") @ Matrix.Rotation(.48, 4, "Y") @ Matrix.Rotation(.05, 4, "Z")
elif CUAL == "candado":
    c, z = celda(1.6, d=.8, aro=cantoClaro, padre=M, y=-.75)
    P = [(.34*math.cos(a), .2+.34*math.sin(a)) for a in [-.95+(math.pi+1.9)*i/40 for i in range(41)]]+[(-.33, -.72), (.33, -.72)]; pon(c, [P], 1.06, z, .15, .036)
    cu = bpy.data.curves.new("asa", "CURVE"); cu.dimensions = "3D"; cu.bevel_depth = .21; cu.bevel_resolution = 12; s = cu.splines.new("POLY"); l = .92
    Q = [(-l, -.54+1.24*i/12) for i in range(13)]+[(l*math.cos(math.pi*(1-i/40)), .7+l*math.sin(math.pi*(1-i/40))) for i in range(1, 40)]+[(l, .7-1.24*i/12) for i in range(13)]
    s.points.add(len(Q)-1); [setattr(p, "co", (x, y, 0, 1)) for p, (x, y) in zip(s.points, Q)]; o = bpy.data.objects.new("asa", cu); cu.materials.append(cantoClaro); E.collection.objects.link(o); o.parent = M; o.location = (0, .74, .36)
    M.matrix_local = Matrix.Rotation(-.16, 4, "X") @ Matrix.Rotation(.46, 4, "Y") @ Matrix.Rotation(.04, 4, "Z")

elif CUAL in ("barrio", "casa"):
    # Celdas vistas desde arriba, con una casa en cada una: las encendidas, unidas con un hilo de luz a la IA. Las vacías son sitio libre.
    aroVivo, aroApagado = material("aroVivo", "7a46c6", Metallic=.3, Roughness=.34, Coat_Weight=.5, Coat_Roughness=.2), material("aroApagado", "3a1d70", Metallic=.25, Roughness=.36, Coat_Weight=.5, Coat_Roughness=.2)
    sueloVivo, suelo = material("sueloVivo", "4b0f86", Metallic=.3, Roughness=.28, Coat_Weight=1.0, Coat_Roughness=.06), material("suelo", "1c0936", Metallic=.2, Roughness=.35, Coat_Weight=1.0, Coat_Roughness=.08)
    pared_, paredApagada = material("pared_", "c9aef2", Roughness=.5, Coat_Weight=.2), material("paredApagada", "5b3d92", Roughness=.55, Coat_Weight=.15)
    tejas = [material("teja0", "7e48d8", Metallic=.1, Roughness=.45, Coat_Weight=.35, Coat_Roughness=.4), material("teja1", "5a2aa8", Metallic=.1, Roughness=.45, Coat_Weight=.35, Coat_Roughness=.4)]; tejaApagada = material("tejaApagada", "2c1258", Metallic=.1, Roughness=.5, Coat_Weight=.3, Coat_Roughness=.4)
    ventana, oscura, hilo, cuenta = brilla("ventana", "ffe6fb", 3.2), material("oscura", "140428", Roughness=.6), brilla("hilo", "f0b0ff", 1.5), brilla("cuenta", "ffe0ff", 4)
    halos, giro = [], .2
    B = grupo(rz=giro, padre=M)
    def loseta(x, y, R, alto, dentro, aro):
        b = .04*R; alza([hexa(R-b, .14), hexa(R*.85+b, .12)], alto-2*b, b, aro, b, grupo(x, y, padre=B)); alza([hexa(R*.87, .12)], alto-.1, 0, dentro, 0, grupo(x, y, padre=B))
    def casa(x, y, z, k, viva, gira, teja, chimenea):
        G = grupo(x, y, z, rz=gira, padre=B, k=k); w, d, h, mu = .9, .72, .5, pared_ if viva else paredApagada
        alza([rect(-w/2, -d/2, w, d, .045)], h-.03, .015, mu, .015, G); W2, H2 = w/2+.12, .46
        alza([[(-W2, 0), (0, H2), (W2, 0), (W2-.14, 0), (0, H2-.135), (-W2+.14, 0)]], d+.14, .02, teja, .02, grupo(0, d/2+.09, h+.03, rx=math.pi/2, padre=G))
        alza([[(-w/2, -.02), (0, H2-.1), (w/2, -.02)]], d-.02, 0, mu, 0, grupo(0, d/2-.01, h+.02, rx=math.pi/2, padre=G))
        for a, c_, w2, h2 in ((-.21, .27, .21, .2), (.23, .18, .19, .36), (0, h+.14, .14, .14)):
            alza([rect(-w2/2, -h2/2, w2, h2, .03)], .03, 0, ventana if viva else oscura, 0, grupo(a, -d/2-.0, c_, rx=math.pi/2, padre=G))
            if viva: halos.append((G, (a, -d/2-.12, c_), .34*k*(w2+h2)/.4, .32))
        if chimenea: alza([rect(-.07, -.07, .14, .14, .03)], .36, .012, teja, .012, grupo(.23, .17, h+.14, padre=G))
    sitio = lambda q, z: (1.03*math.sqrt(3)*(q+z/2), 1.03*1.5*z)
    if CUAL == "casa":
        for q, z, al, viva in ((0, 0, .62, 1), (1, 0, .34, 0), (0, 1, .44, 0), (-1, 1, .3, 0)): loseta(*sitio(q, z), 1, al, sueloVivo if viva else suelo, aroVivo if viva else aroApagado)
        casa(0, 0, .56, 1.16, True, -giro*.55, tejas[0], True); M.matrix_local = Matrix.Rotation(-1.06, 4, "X")
    else:
        vivas, apagadas = {(1, 0), (0, 1), (-1, 1), (-1, 0), (0, -1), (1, -1), (2, -1), (-2, 1), (0, 2), (0, -2), (1, 1), (-1, -1)}, {(2, -2), (-2, 2)}
        for q in range(-2, 3):
            for z in range(-2, 3):
                if abs(q+z) > 2 or (q, z) == (0, 0): continue
                n = max(abs(q), abs(z), abs(q+z)); x, y = sitio(q, z); viva = (q, z) in vivas; al = (0, .5, .28)[n]+((q*7+z*3+21) % 4)*.06
                loseta(x, y, 1, al, sueloVivo if viva else suelo, aroVivo if viva else aroApagado)
                if not viva and (q, z) not in apagadas: continue
                k = 1.06 if n == 1 else 1.02; casa(x, y, al-.06, k, viva, -giro+((q*5+z*11+30) % 5-2)*.09, tejas[(q+2*z+9) % 2] if viva else tejaApagada, (q*3+z+12) % 3 == 0)
                if not viva: continue
                l = math.hypot(x, y); p0, p2 = Vector((x, y, al+k*.97)), Vector((.98*x/l, .98*y/l, 1.16)); p1 = (p0+p2)/2; p1.z += .42+.42*(n-1); cur = lambda t: p0*(1-t)**2+p1*2*(1-t)*t+p2*t*t
                cu = bpy.data.curves.new("hilo", "CURVE"); cu.dimensions = "3D"; cu.bevel_depth = .014; cu.bevel_resolution = 4; cu.materials.append(hilo); sp = cu.splines.new("POLY"); sp.points.add(48)
                for i, pt in enumerate(sp.points): pt.co = (*cur(i/48), 1)
                o = bpy.data.objects.new("hilo", cu); E.collection.objects.link(o); o.parent = B; o.visible_shadow = False
                g = cur(.25+.5*(((q*3+z*5+20) % 7)/7)); bpy.ops.mesh.primitive_uv_sphere_add(radius=.045, segments=24, ring_count=16); e = bpy.context.object; e.parent = B; e.location = g; e.data.materials.append(cuenta); e.visible_shadow = False; halos.append((B, tuple(g), .3, .6))
        loseta(0, 0, 1.16, 1.02, pared, cantoClaro)
        b = grupo(padre=B); b.matrix_local = Matrix.Translation((0, -.1, 1.86)) @ Matrix.Rotation(-giro, 4, "Z") @ Matrix.Rotation(.98, 4, "X"); simbolo(b, "bocadillo", 1.02, 0, .2, .045); M.matrix_local = Matrix.Rotation(-.98, 4, "X")
    # Los resplandores: una lámina de cara a quien mira, que se difumina hacia fuera.
    h = bpy.data.materials.new("halo"); h.use_nodes = True; N, L = h.node_tree.nodes, h.node_tree.links; N.clear()
    co, le, ra, em, tr, mi, ou = [N.new("ShaderNode"+n) for n in ("TexCoord", "VectorMath", "ValToRGB", "Emission", "BsdfTransparent", "MixShader", "OutputMaterial")]
    le.operation = "LENGTH"; L.new(co.outputs["Object"], le.inputs[0]); L.new(le.outputs["Value"], ra.inputs[0]); ra.color_ramp.interpolation = "EASE"; ra.color_ramp.elements[0].color = (.42, .42, .42, 1); ra.color_ramp.elements[1].color = (0, 0, 0, 1)
    em.inputs[0].default_value = lin("e29bff"); em.inputs[1].default_value = .9; L.new(ra.outputs[0], mi.inputs[0]); L.new(tr.outputs[0], mi.inputs[1]); L.new(em.outputs[0], mi.inputs[2]); L.new(mi.outputs[0], ou.inputs[0])
    bpy.context.view_layer.update()
    for padre, donde, radio, _ in halos:
        bpy.ops.mesh.primitive_circle_add(vertices=40, radius=1, fill_type="NGON"); o = bpy.context.object; o.data.materials.append(h); o.location = padre.matrix_world @ Vector(donde); o.scale = (radio,)*3
        for v in ("visible_shadow", "visible_diffuse", "visible_glossy"): setattr(o, v, False)

# --- luces: una ventana grande arriba a la izquierda, filos lila y un rebote magenta por debajo ---
w = bpy.data.worlds.new("w"); E.world = w; w.use_nodes = True; w.node_tree.nodes["Background"].inputs[0].default_value = lin("4a1d70"); w.node_tree.nodes["Background"].inputs[1].default_value = .55
def luz(x, y, z, ancho, alto, color, fuerza, a=(0, 0, 0)):
    l = bpy.data.lights.new("l", "AREA"); l.shape = "RECTANGLE"; l.size, l.size_y = ancho, alto; l.color = lin(color)[:3]; l.energy = fuerza
    o = bpy.data.objects.new("l", l); E.collection.objects.link(o); o.location = (x, y, z); o.rotation_euler = (Vector(a)-Vector((x, y, z))).to_track_quat("-Z", "Y").to_euler()
luz(-6, 7, 8, 5, 3.2, "fff8ff", 950); luz(5.5, 6.5, 5, .9, 6, "e7d3ff", 420); luz(8, .5, 3.5, 1.2, 5, "b46bff", 330); luz(-8.5, -1, 3, 1.1, 5, "8a3bff", 260)
luz(-1, -8, 4.5, 5, 1.2, "c03af5", 150 if CUAL in ("barrio", "casa") else 430); luz(4.5, -6.5, 5, 1.6, 1.2, "ff52ef", 240); luz(0, 1.5, 13, 9, .5, "ffffff", 190)

# --- cámara: la misma de siempre, ajustada a lo que hay ---
bpy.context.view_layer.update()
deps = bpy.context.evaluated_depsgraph_get(); P = []
for o in E.objects:
    if o.type in ("MESH", "CURVE"):
        e = o.evaluated_get(deps); P += [e.matrix_world @ Vector(v) for v in e.bound_box]
lo, hi = [min(p[i] for p in P) for i in range(3)], [max(p[i] for p in P) for i in range(3)]; c = [(a+b)/2 for a, b in zip(lo, hi)]; t = [b-a for a, b in zip(lo, hi)]
cam = bpy.data.cameras.new("c"); cam.sensor_fit = "VERTICAL"; cam.angle = math.radians(24); k = bpy.data.objects.new("c", cam); E.collection.objects.link(k); E.camera = k
alto = round(ANCHO*t[1]/t[0]); k.location = (c[0], c[1], c[2]+t[1]/2/math.tan(math.radians(12))*1.12+t[2]/2)
r = E.render; r.engine = "CYCLES"; r.resolution_x, r.resolution_y, r.resolution_percentage = ANCHO, alto, 100; r.film_transparent = True; r.image_settings.file_format = "PNG"; r.image_settings.color_mode = "RGBA"; r.filepath = SALE
y = E.cycles; y.device = "CPU"; y.samples = 120; y.use_adaptive_sampling = True; y.adaptive_threshold = .012; y.max_bounces = 10; y.transparent_max_bounces = 8; y.caustics_reflective = y.caustics_refractive = False; y.sample_clamp_indirect = 6
y.use_denoising = False # no hace falta: se encoge después
E.view_settings.view_transform = "Filmic"; E.view_settings.look = "High Contrast"; E.view_settings.exposure = .35
bpy.ops.render.render(write_still=True)
