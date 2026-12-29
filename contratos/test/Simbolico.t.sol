// SPDX-License-Identifier: Apache-2.0
pragma solidity 0.8.39;

import {Test} from "forge-std/Test.sol";
import {Caja} from "../src/Caja.sol";
import {Fondo} from "../src/Fondo.sol";
import {Liquidador} from "../src/Liquidador.sol";
import {Moneda} from "../src/Moneda.sol";

/// @dev Lo que ofrece Halmos para trabajar con valores cualesquiera.
interface SVM {
    function enableSymbolicStorage(address) external;
    function createCalldata(string memory) external pure returns (bytes memory);
    function createBytes32(string memory) external pure returns (bytes32);
}

// Dónde guarda la Moneda su fecha de apertura. Si cambia de sitio, `_cualquierFecha` lo nota.
bytes32 constant HUECO_APERTURA = bytes32(uint256(7));

/// @dev Lo único que la Moneda pregunta al Liquidador.
contract SoloEmpresa {
    address public constant EMPRESA = address(0x5555);
}

/// @dev Demostraciones, no pruebas al azar: valen para cualquier llamante, función, dato, saldo y hora. `forge test` no
/// las ejecuta. Hace falta Halmos 0.3.3:
///   FOUNDRY_PROFILE=simbolico halmos --match-contract Simbolico --loop 10
contract SimbolicoTest is Test {
    SVM constant svm = SVM(address(uint160(uint256(keccak256("svm cheat code")))));
    address constant LIQ = address(0x1111);
    address constant CAJA = address(0x2222);
    address constant BOVEDA = address(0x3333);
    address constant FONDO = address(0x4444);
    address constant EMPRESA = address(0x5555);
    uint256 constant FIN = 1_900_000_000;
    Moneda ensayo;
    Moneda normal;

    function setUp() public {
        vm.warp(1_800_000_000);
        vm.etch(LIQ, type(SoloEmpresa).runtimeCode);
        ensayo = new Moneda("E", "E", LIQ, CAJA, BOVEDA, FONDO, 1_800_000_000, 1800, FIN, 0);
        normal = new Moneda("N", "N", LIQ, CAJA, BOVEDA, FONDO, 1_800_000_000, 86400, 0, 0);
        _cualquierFecha(ensayo);
        _cualquierFecha(normal);
    }

    /// Todo lo de aquí vale para cualquier fecha de apertura: abierta, cerrada o anunciada.
    function _cualquierFecha(Moneda m) private {
        bytes32 fecha = svm.createBytes32("apertura");
        vm.store(address(m), HUECO_APERTURA, fecha);
        require(m.apertura() == uint256(fecha));
    }

    /// Cerrada, por la fecha que sea: con cualquier saldo, permiso, llamante, función y datos, si quien llama no es la Caja
    /// ni el Liquidador, solo puede subir el saldo de la Caja.
    function check_cerrada_nadie_recibe_de_otra_persona(address quien, address persona, uint256 ahora) public {
        vm.assume(quien != CAJA && quien != LIQ);
        vm.assume(persona != CAJA);
        svm.enableSymbolicStorage(address(normal));
        vm.etch(CAJA, hex"fe"); // la Caja es un contrato que no sabe firmar
        vm.assume(normal.allowance(CAJA, quien) == 0); // no puede existir: la Caja no sabe dar permisos
        vm.warp(ahora);
        vm.assume(!normal.abiertaEn(ahora));
        uint256 antes = normal.balanceOf(persona);
        bytes memory datos = svm.createCalldata("Moneda");
        vm.prank(quien);
        (bool bien,) = address(normal).call(datos);
        vm.assume(bien);
        assert(normal.balanceOf(persona) <= antes);
    }

    /// Cerrada: ninguna llamada de nadie cambia un permiso.
    function check_cerrada_sin_permisos(address quien, address dueno, address gastador, uint256 ahora) public {
        svm.enableSymbolicStorage(address(normal));
        vm.warp(ahora);
        vm.assume(!normal.abiertaEn(ahora));
        uint256 antes = normal.allowance(dueno, gastador);
        bytes memory datos = svm.createCalldata("Moneda");
        vm.prank(quien);
        (bool bien,) = address(normal).call(datos);
        vm.assume(bien);
        assert(normal.allowance(dueno, gastador) == antes);
    }

    /// La fecha de apertura solo la cambia la empresa, solo hacia antes y solo a dentro de 7 DIA justos.
    function check_la_apertura_solo_la_adelanta_la_empresa(address quien, uint256 ahora) public {
        vm.assume(ahora < 2 ** 40);
        svm.enableSymbolicStorage(address(normal));
        vm.warp(ahora);
        uint256 antes = normal.apertura();
        bytes memory datos = svm.createCalldata("Moneda");
        vm.prank(quien);
        (bool bien,) = address(normal).call(datos);
        vm.assume(bien);
        uint256 despues = normal.apertura();
        assert(despues == antes || (quien == EMPRESA && despues < antes && despues == ahora + 7 * 86400));
    }

    /// Adelantarla no cambia lo que se sabía de un momento anterior a dentro de 7 DIA, y no cierra nada. Las demás
    /// funciones ni siquiera tocan la fecha: es la demostración anterior.
    function check_lo_ya_sabido_no_cambia(address quien, uint256 t, uint256 ahora) public {
        // Ninguna fecha llega a 2 ** 40, que es el año 36812: el Liquidador no admite un DIA tan largo.
        vm.assume(ahora < 2 ** 40 && t < 2 ** 40 && normal.apertura() < 2 ** 40);
        vm.warp(ahora);
        bool antes = normal.abiertaEn(t);
        vm.prank(quien);
        (bool bien,) = address(normal).call(abi.encodeCall(normal.abrir, ()));
        vm.assume(bien);
        bool despues = normal.abiertaEn(t);
        assert(despues || !antes);
        assert(despues == antes || t >= ahora + 7 * 86400);
    }

    /// Un ensayo no está abierto en ningún momento, sea cual sea su fecha guardada.
    function check_ensayo_no_se_abre_nunca(uint256 t) public view {
        assert(!ensayo.abiertaEn(t));
    }

    /// Ensayo: con cualquier saldo, permiso, llamante, función y datos, si quien llama no es la Caja ni el Liquidador,
    /// el saldo de una persona no puede subir.
    function check_ensayo_nadie_recibe_de_otra_persona(address quien, address persona, uint256 ahora) public {
        vm.assume(quien != CAJA && quien != LIQ);
        vm.assume(persona != CAJA && persona != BOVEDA && persona != FONDO);
        vm.assume(ahora >= 1_800_000_000 && ahora < 2 ** 40);
        svm.enableSymbolicStorage(address(ensayo));
        vm.etch(CAJA, hex"fe"); // la Caja es un contrato que no sabe firmar
        vm.assume(ensayo.allowance(CAJA, quien) == 0); // no puede existir: ver check_ensayo_sin_permisos
        vm.warp(ahora);
        uint256 antes = ensayo.balanceOf(persona);
        bytes memory datos = svm.createCalldata("Moneda");
        vm.prank(quien);
        (bool bien,) = address(ensayo).call(datos);
        vm.assume(bien);
        assert(ensayo.balanceOf(persona) <= antes);
    }

    /// Ensayo: pasada la fecha final, ninguna llamada de nadie hace subir ningún saldo.
    function check_ensayo_terminado_nada_sube(address quien, address cuenta, uint256 ahora) public {
        vm.assume(ahora >= FIN && ahora < 2 ** 40);
        svm.enableSymbolicStorage(address(ensayo));
        vm.warp(ahora);
        uint256 antes = ensayo.balanceOf(cuenta);
        uint256 creado = ensayo.acunado();
        bytes memory datos = svm.createCalldata("Moneda");
        vm.prank(quien);
        (bool bien,) = address(ensayo).call(datos);
        vm.assume(bien);
        assert(ensayo.balanceOf(cuenta) <= antes);
        assert(ensayo.acunado() == creado);
    }

    /// Ensayo: nadie puede dar permiso sobre sus monedas, haga lo que haga.
    function check_ensayo_sin_permisos(address quien, address dueno, address gastador) public {
        uint256 antes = ensayo.allowance(dueno, gastador);
        bytes memory datos = svm.createCalldata("Moneda");
        vm.prank(quien);
        (bool bien,) = address(ensayo).call(datos);
        vm.assume(bien);
        assert(ensayo.allowance(dueno, gastador) == antes);
    }

    /// Cualquier moneda: solo el Liquidador cambia lo creado o la próxima época.
    function check_solo_el_liquidador_crea(address quien) public {
        vm.assume(quien != LIQ);
        svm.enableSymbolicStorage(address(normal));
        uint256 creado = normal.acunado();
        uint32 proxima = normal.proximaEpoca();
        uint256 total = normal.totalSupply();
        vm.assume(total >= normal.balanceOf(quien)); // el total es la suma de los saldos
        bytes memory datos = svm.createCalldata("Moneda");
        vm.prank(quien);
        (bool bien,) = address(normal).call(datos);
        vm.assume(bien);
        assert(normal.acunado() == creado);
        assert(normal.proximaEpoca() == proxima);
        assert(normal.totalSupply() <= total);
    }

    /// Moneda normal: sin su firma ni su permiso, nadie toca las monedas de otra persona.
    function check_normal_sin_permiso_no_se_toca(address quien, address persona, address a, uint256 v) public {
        vm.assume(quien != persona);
        svm.enableSymbolicStorage(address(normal));
        vm.assume(normal.allowance(persona, quien) == 0);
        vm.assume(v > 0);
        vm.prank(quien);
        (bool bien,) = address(normal).call(abi.encodeCall(normal.transferFrom, (persona, a, v)));
        assert(!bien);
    }

    /// Moneda normal: ninguna llamada de nadie da un permiso sobre las monedas del Fondo.
    function check_normal_el_fondo_no_da_permisos(address quien, address gastador) public {
        uint256 antes = normal.allowance(FONDO, gastador);
        bytes memory datos = svm.createCalldata("Moneda");
        vm.prank(quien);
        (bool bien,) = address(normal).call(datos);
        vm.assume(bien);
        assert(normal.allowance(FONDO, gastador) == antes);
    }

    /// El reparto y los límites al crear, con cualquier estado de partida posible.
    function check_acunar(uint32 e, uint256 u, uint256 ahora) public {
        vm.assume(ahora >= 1_800_000_000 && ahora < 2 ** 40);
        svm.enableSymbolicStorage(address(normal));
        uint256 creado = normal.acunado();
        uint32 proxima = normal.proximaEpoca();
        uint256 c = normal.balanceOf(CAJA);
        uint256 b = normal.balanceOf(BOVEDA);
        uint256 f = normal.balanceOf(FONDO);
        vm.assume(creado <= 1e27 && c <= 1e27 && b <= 1e27 && f <= 1e27 && normal.totalSupply() <= 1e27);
        vm.warp(ahora);
        vm.prank(LIQ);
        (bool bien,) = address(normal).call(abi.encodeCall(normal.acunar, (e, u)));
        vm.assume(bien);
        assert(e >= proxima);
        assert(normal.proximaEpoca() == e + 1);
        assert(ahora >= 1_800_000_000 + (uint256(e) + 1) * 7 * 86400);
        assert(u > 0);
        assert(normal.acunado() == creado + 20 * u);
        assert(normal.acunadoAntes(e) == creado);
        assert(normal.balanceOf(CAJA) == c + 17 * u);
        assert(normal.balanceOf(BOVEDA) == b + 2 * u);
        assert(normal.balanceOf(FONDO) == f + u);
    }

    /// Tope: con el presupuesto máximo de cualquier época nunca se pasa de CAP.
    function check_tope(uint256 creado, uint256 k) public pure {
        vm.assume(creado <= 1e27);
        vm.assume(k >= 52 && k <= 520);
        uint256 u = (1e27 - creado) * k / 3_120_000;
        assert(creado + 20 * u <= 1e27);
    }
}

/// @dev Lo mismo para los permisos del Fondo, la Caja y las sillas.
contract SimbolicoRedTest is Test {
    SVM constant svm = SVM(address(uint160(uint256(keccak256("svm cheat code")))));
    Liquidador liq;
    Fondo fondo;
    Caja caja;

    function setUp() public {
        vm.warp(1_800_000_000);
        address[9] memory a;
        for (uint256 i; i < 9; ++i) {
            a[i] = address(uint160(0x9000 + i));
        }
        liq = new Liquidador("N", "N", address(0x77), a, 1_800_000_000, 86400, 0, 1_800_000_000 + 365 * 86400);
        fondo = liq.FONDO();
        caja = liq.CAJA();
    }

    /// Nadie, ni el Liquidador ni el propio Fondo, puede dar o quitar papeles ni cambiar el plazo.
    function check_el_fondo_no_cambia_de_manos(address quien, bytes32 papel, address cuenta, uint256 plazo) public {
        vm.startPrank(quien);
        (bool a,) = address(fondo).call(abi.encodeCall(fondo.grantRole, (papel, cuenta)));
        (bool b,) = address(fondo).call(abi.encodeCall(fondo.revokeRole, (papel, cuenta)));
        (bool c,) = address(fondo).call(abi.encodeCall(fondo.updateDelay, (plazo)));
        assert(!a && !b && !c);
    }

    /// Solo el Liquidador propone o cancela.
    function check_solo_el_liquidador_propone(address quien, address d, uint256 v, bytes32 p, bytes32 sal, uint256 t)
        public
    {
        vm.assume(quien != address(liq));
        vm.startPrank(quien);
        (bool a,) = address(fondo).call(abi.encodeCall(fondo.schedule, (d, v, "", p, sal, t)));
        (bool b,) = address(fondo).call(abi.encodeCall(fondo.cancel, (p)));
        assert(!a && !b);
    }

    /// Lo que se destruye de lo gastado: todo si la época terminó antes de la apertura, sea cual sea; si no, el 30 %.
    function check_lo_que_se_destruye(uint32 e, uint256 uso, uint256 fecha) public {
        vm.assume(uso <= 1e27);
        Moneda m = liq.MONEDA();
        vm.store(address(m), HUECO_APERTURA, bytes32(fecha));
        assert(m.apertura() == fecha);
        uint256 q = caja.quemaDe(e, uso);
        assert(q <= uso);
        if (1_800_000_000 + (uint256(e) + 1) * 7 * 86400 < fecha) assert(q == uso);
        else assert(q == uso * 30 / 100);
    }

    /// Solo el Liquidador abre épocas.
    function check_solo_el_liquidador_abre(address quien, uint32 e, bytes32 r, uint256 n, uint256 u) public {
        vm.assume(quien != address(liq));
        vm.prank(quien);
        (bool a,) = address(caja).call(abi.encodeCall(caja.abrirEpoca, (e, r, n, u)));
        assert(!a);
    }

    /// Pasados 28 DIA desde que se podía ejecutar, no se ejecuta; y los lotes, nunca.
    function check_lo_viejo_no_se_ejecuta(address quien, address d, uint256 v, bytes32 p, bytes32 sal, uint256 ahora)
        public
    {
        bytes32 id = fondo.hashOperation(d, v, "", p, sal);
        vm.prank(address(liq));
        fondo.schedule(d, v, "", p, sal, 7 * 86400);
        uint256 lista = fondo.getTimestamp(id);
        vm.assume(ahora > lista + 28 * 86400 && ahora < 2 ** 40);
        vm.warp(ahora);
        vm.startPrank(quien);
        (bool a,) = address(fondo).call(abi.encodeCall(fondo.execute, (d, v, "", p, sal)));
        (bool b,) = address(fondo)
            .call(abi.encodeCall(fondo.executeBatch, (new address[](0), new uint256[](0), new bytes[](0), p, sal)));
        assert(!a && !b);
    }

    /// nombrar: solo el Fondo, nunca una silla ganada, nunca repetir titular ni dejarla vacía, y sin tocar el plazo.
    /// Las sillas 0 y 8 tienen cualquier contenido; las demás, el del nacimiento.
    function check_nombrar(address quien, address actual, address nuevo, uint256 ahora) public {
        vm.assume(ahora >= 1_800_000_000 && ahora < 2 ** 39);
        vm.warp(ahora);
        vm.store(address(liq), bytes32(uint256(11)), svm.createBytes32("silla0"));
        vm.store(address(liq), bytes32(uint256(19)), svm.createBytes32("silla8"));
        vm.store(address(liq), keccak256(abi.encode(nuevo, uint256(30))), bytes32(ahora)); // ha dado su permiso
        (address antes, uint40 hasta,, bool merito) = liq.asiento(8);
        (address otro,,,) = liq.asiento(0);
        vm.prank(quien);
        (bool bien,) = address(liq).call(abi.encodeCall(liq.nombrar, (8, actual, nuevo)));
        vm.assume(bien);
        assert(quien == address(fondo));
        assert(antes == actual);
        assert(!merito);
        assert(nuevo != address(0));
        assert(nuevo != otro);
        assert(nuevo != antes);
        (address ahoraEs, uint40 h,, bool m) = liq.asiento(8);
        assert(ahoraEs == nuevo && h == hasta && !m);
    }

    /// Sin su permiso reciente, no se nombra a nadie.
    function check_nombrar_sin_permiso(address quien, address actual, address nuevo, uint256 ahora) public {
        vm.assume(ahora >= 1_800_000_000 && ahora < 2 ** 39);
        vm.warp(ahora);
        for (uint256 z; z < 9; ++z) {
            vm.prank(quien);
            (bool bien,) = address(liq).call(abi.encodeCall(liq.nombrar, (z, actual, nuevo)));
            assert(!bien);
        }
    }
}
