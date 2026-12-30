// SPDX-License-Identifier: Apache-2.0
pragma solidity 0.8.39;

import {Caja} from "../../src/Caja.sol";
import {Liquidador} from "../../src/Liquidador.sol";
import {Base} from "../Base.sol";

/// @dev Cuenta que es un contrato y hace trampas cuando le preguntan si una firma vale.
contract Tramposa {
    enum Modo {
        SiASTodo,
        Reentra,
        QuemaGas,
        MienteEnElEnsayo
    }

    Modo public modo;
    Liquidador public liq;
    bytes public otra;

    function poner(Modo m, Liquidador l, bytes calldata o) external {
        (modo, liq, otra) = (m, l, o);
    }

    function isValidSignature(bytes32, bytes calldata) external returns (bytes4) {
        if (modo == Modo.Reentra) {
            (bool bien,) = address(liq).call(otra);
            if (!bien) return 0xffffffff;
        }
        if (modo == Modo.QuemaGas) {
            while (true) {}
        }
        if (modo == Modo.MienteEnElEnsayo && tx.gasprice != 0) return 0xffffffff;
        return 0x1626ba7e;
    }

    function llamar(address a, bytes calldata d) external returns (bool bien, bytes memory r) {
        return a.call(d);
    }
}

/// @dev Código prestado (EIP-7702) que no sabe comprobar firmas, y otro que dice que sí a todas.
contract SinFirmas {
    receive() external payable {}
}

contract DiceQueSi {
    function isValidSignature(bytes32, bytes calldata) external pure returns (bytes4) {
        return 0x1626ba7e;
    }

    receive() external payable {}
}

/// @dev Revisión del relevo por mayoría hecha por quien no lo escribió.
contract MayoriaATest is Base {
    uint256 constant U = 1e21;
    address[] gente;

    function setUp() public {
        _desplegar(86400, 0, 365);
        for (uint256 i; i < 12; ++i) {
            gente.push(_persona(string.concat("persona", vm.toString(i))));
        }
    }

    function _orden(address[] memory a) private pure returns (address[] memory b) {
        b = new address[](a.length);
        for (uint256 i; i < a.length; ++i) {
            uint256 j = i;
            for (; j > 0 && b[j - 1] > a[i]; --j) {
                b[j] = b[j - 1];
            }
            b[j] = a[i];
        }
    }

    function _todas(Liquidador.Relevo memory r, address[] memory a)
        private
        view
        returns (address[] memory l, bytes[] memory f)
    {
        l = _orden(a);
        f = new bytes[](l.length);
        bytes32 h = liq.resumenRelevo(r);
        for (uint256 i; i < l.length; ++i) {
            f[i] = claveDe[l[i]] == 0 ? bytes("contrato") : _firma(l[i], h);
        }
    }

    function _nueve(string memory quien) private returns (Liquidador.Relevo memory r) {
        for (uint256 i; i < 9; ++i) {
            r.nuevos[i] = _persona(string.concat(quien, vm.toString(i)));
        }
        r.caduca = uint40(block.timestamp + 14 * DIA);
    }

    /// Semanas en las que cada cual gana lo que dice `cuanto`; lo que sobra, `resto`.
    function _semanas(uint32 n, address[] memory a, uint256[] memory cuanto, address resto) private {
        for (uint32 k; k < n; ++k) {
            uint32 e = moneda.proximaEpoca();
            Pago[] memory p = new Pago[](a.length + 1);
            uint256 suma;
            for (uint256 i; i < a.length; ++i) {
                p[i] = Pago(a[i], cuanto[i], 0);
                suma += cuanto[i];
            }
            p[a.length] = Pago(resto, 17 * U - suma, 0);
            _pagarEpoca(e, U, 0, p);
        }
    }

    function _pasan(uint256 hasta) private {
        while (block.timestamp < hasta) {
            uint256 t = block.timestamp + 40 * DIA;
            vm.warp(t < hasta ? t : hasta);
            _vivas(0, 9);
        }
    }

    // ------------------------------------------------------------ 1. con menos de la mitad

    /// Un contrato que cobra no suma más de una vez ni consigue nada al reentrar, y solo estorba en la entrega en la que va.
    function test_cuentas_que_son_contratos_tramposos() public {
        Tramposa t = new Tramposa();
        address[] memory a = new address[](4);
        uint256[] memory c = new uint256[](4);
        (a[0], a[1], a[2], a[3]) = (address(t), gente[0], gente[1], gente[2]);
        (c[0], c[1], c[2], c[3]) = (3 * U, 3 * U, 3 * U, 3 * U); // quedan 5 para otro: 12 de 17
        _semanas(3, a, c, makeAddr("otro"));
        _pasan(GENESIS + 548 * DIA);
        Liquidador.Relevo memory r = _nueve("nuevo");
        address[] memory sola = new address[](1);
        sola[0] = address(t);
        bytes[] memory f1 = new bytes[](1);
        // Ella sola, repetida cuantas veces quiera y desde donde quiera: cuenta una.
        for (uint256 k; k < 4; ++k) {
            vm.prank(gente[k]);
            liq.relevar(r, sola, f1);
            (uint256 suma,) = liq.apoyos(liq.resumenRelevo(r), gente[k]);
            assertEq(suma, 9 * U);
            vm.prank(gente[k]);
            vm.expectRevert(Liquidador.CuentasDesordenadas.selector);
            liq.relevar(r, sola, f1);
        }
        // Reentra en relevar, en presente y en ocupar mientras le preguntan: es una llamada de solo lectura.
        bytes[3] memory otras = [
            abi.encodeCall(liq.relevar, (r, sola, f1)),
            abi.encodeCall(liq.presente, ()),
            abi.encodeCall(liq.ocupar, (0))
        ];
        for (uint256 k; k < 3; ++k) {
            t.poner(Tramposa.Modo.Reentra, liq, otras[k]);
            vm.prank(cualquiera);
            vm.expectRevert(abi.encodeWithSelector(Liquidador.FirmaInvalida.selector, 0));
            liq.relevar(r, sola, f1);
        }
        // Miente: pasa el ensayo y falla en la de verdad. O se come el gas. Se la deja fuera y el resto basta.
        (address[] memory l, bytes[] memory f) = _todas(r, a);
        t.poner(Tramposa.Modo.MienteEnElEnsayo, liq, "");
        uint256 foto = vm.snapshotState();
        liq.relevar(r, l, f);
        assertEq(liq.relevos(), 1, "el ensayo va bien");
        vm.revertToState(foto);
        vm.txGasPrice(1 gwei);
        vm.expectPartialRevert(Liquidador.FirmaInvalida.selector);
        liq.relevar(r, l, f);
        t.poner(Tramposa.Modo.QuemaGas, liq, "");
        vm.expectRevert();
        liq.relevar{gas: 5_000_000}(r, l, f);
        address[] memory b = new address[](3);
        (b[0], b[1], b[2]) = (gente[0], gente[1], gente[2]);
        (l, f) = _todas(r, b);
        liq.relevar(r, l, f);
        assertEq(liq.relevos(), 1);
        assertEq(_titular(0), r.nuevos[0]);
    }

    /// Una firma vuelta del revés (la otra solución de la curva) o la corta de 64 bytes no vale, así que no hay dos firmas de una.
    function test_firmas_maleables() public {
        address[] memory a = new address[](1);
        uint256[] memory c = new uint256[](1);
        (a[0], c[0]) = (gente[0], 9 * U);
        _semanas(1, a, c, makeAddr("otro"));
        _pasan(GENESIS + 548 * DIA);
        Liquidador.Relevo memory r = _nueve("nuevo");
        bytes32 h = liq.resumenRelevo(r);
        (uint8 v, bytes32 x, bytes32 s) = vm.sign(claveDe[gente[0]], h);
        uint256 n = 0xFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFEBAAEDCE6AF48A03BBFD25E8CD0364141;
        bytes[] memory f = new bytes[](1);
        f[0] = abi.encodePacked(x, bytes32(n - uint256(s)), v == 27 ? uint8(28) : uint8(27));
        vm.expectRevert(abi.encodeWithSelector(Liquidador.FirmaInvalida.selector, 0));
        liq.relevar(r, a, f);
        f[0] = abi.encodePacked(x, bytes32(uint256(s) | (uint256(v - 27) << 255)));
        vm.expectRevert(abi.encodeWithSelector(Liquidador.FirmaInvalida.selector, 0));
        liq.relevar(r, a, f);
        f[0] = abi.encodePacked(x, s, v);
        liq.relevar(r, a, f);
        assertEq(liq.relevos(), 1);
    }

    /// Bits de más en una dirección o en la fecha: la llamada falla entera. No hay forma de que se firme una cosa y se cumpla otra.
    function test_datos_sucios_no_pasan() public {
        address[] memory a = new address[](1);
        uint256[] memory c = new uint256[](1);
        (a[0], c[0]) = (gente[0], 9 * U);
        _semanas(1, a, c, makeAddr("otro"));
        _pasan(GENESIS + 548 * DIA);
        Liquidador.Relevo memory r = _nueve("nuevo");
        (address[] memory l, bytes[] memory f) = _todas(r, a);
        bytes memory d = abi.encodeCall(liq.relevar, (r, l, f));
        uint256 foto = vm.snapshotState();
        for (uint256 k; k < 10; ++k) {
            bytes memory e = bytes.concat(d);
            e[4 + 32 * k] = 0x01; // el byte más alto de nuevos[k] o, en la décima, de caduca
            (bool bien,) = address(liq).call(e);
            assertFalse(bien);
        }
        (bool si,) = address(liq).call(d);
        assertTrue(si);
        assertEq(liq.relevos(), 1);
        vm.revertToState(foto);
    }

    /// Dos relevos cruzados, entregados a trozos por personas distintas: gana el primero que llega a la mitad y lo del otro ya no
    /// sirve, tampoco lo que llevaba contado. Quien copia las firmas de otro solo consigue que se cumpla lo mismo.
    function test_dos_relevos_a_la_vez() public {
        address[] memory a = new address[](4);
        uint256[] memory c = new uint256[](4);
        for (uint256 i; i < 4; ++i) {
            (a[i], c[i]) = (gente[i], 4 * U); // 16 de 17: con tres basta
        }
        _semanas(2, a, c, makeAddr("otro"));
        _pasan(GENESIS + 548 * DIA);
        Liquidador.Relevo memory r = _nueve("uno");
        Liquidador.Relevo memory s = _nueve("dos");
        (address[] memory l, bytes[] memory f) = _todas(r, a);
        (, bytes[] memory g) = _todas(s, a); // firman las dos
        address[] memory x = new address[](2);
        bytes[] memory y = new bytes[](2);
        (x[0], x[1], y[0], y[1]) = (l[0], l[1], f[0], f[1]);
        liq.relevar(r, x, y);
        (y[0], y[1]) = (g[0], g[1]);
        vm.prank(gente[5]);
        liq.relevar(s, x, y);
        assertEq(liq.relevos(), 0);
        (x[0], x[1], y[0], y[1]) = (l[2], l[3], g[2], g[3]);
        vm.prank(gente[5]);
        liq.relevar(s, x, y);
        assertEq(liq.relevos(), 1);
        assertEq(_titular(0), s.nuevos[0]);
        (y[0], y[1]) = (f[2], f[3]);
        vm.expectRevert(abi.encodeWithSelector(Liquidador.FirmaInvalida.selector, 0));
        liq.relevar(r, x, y);
        vm.prank(gente[5]);
        vm.expectRevert(abi.encodeWithSelector(Liquidador.FirmaInvalida.selector, 0));
        liq.relevar(s, l, g); // ni el que se cumplió se repite
        assertEq(liq.relevos(), 1);
    }

    /// Una cuenta normal con código prestado (EIP-7702) no suma dos veces ni aunque cambie de código entre dos entregas: con uno que no
    /// sabe de firmas, la suya de siempre no vale; con uno que dice que sí a todo, cualquiera la apunta, una vez y con lo suyo.
    function test_cuentas_con_codigo_prestado() public {
        vm.setEvmVersion("prague");
        address[] memory a = new address[](2);
        uint256[] memory c = new uint256[](2);
        (a[0], a[1], c[0], c[1]) = (gente[0], gente[1], 8 * U, 8 * U); // con las dos, 16 de 17; con una, 8: no llega
        _semanas(2, a, c, makeAddr("otro"));
        _pasan(GENESIS + 548 * DIA);
        Liquidador.Relevo memory r = _nueve("nuevo");
        address[] memory sola = new address[](1);
        sola[0] = gente[0];
        bytes[] memory f = new bytes[](1);
        f[0] = _firma(gente[0], liq.resumenRelevo(r));
        SinFirmas malo = new SinFirmas();
        DiceQueSi si = new DiceQueSi();
        vm.signAndAttachDelegation(address(malo), claveDe[gente[0]]);
        _unEnvio();
        vm.expectRevert(abi.encodeWithSelector(Liquidador.FirmaInvalida.selector, 0));
        liq.relevar(r, sola, f);
        vm.signAndAttachDelegation(address(si), claveDe[gente[0]]);
        _unEnvio();
        f[0] = "";
        for (uint256 k; k < 3; ++k) {
            address q = gente[5 + k];
            vm.prank(q);
            liq.relevar(r, sola, f);
            (uint256 suma,) = liq.apoyos(liq.resumenRelevo(r), q);
            assertEq(suma, 16 * U);
            vm.prank(q);
            vm.expectRevert(Liquidador.CuentasDesordenadas.selector);
            liq.relevar(r, sola, f);
        }
        assertEq(liq.relevos(), 0);
    }

    function _unEnvio() private {
        (bool bien,) = cualquiera.call("");
        assertTrue(bien);
    }

    /// Todo a la vez: unas cuentas publicadas, una acción y un nombramiento anunciados, y dos sillas pedidas. Un intento con menos de
    /// la mitad no mueve nada; el relevo cambia las sillas y lo que quedaba a medias lo pueden parar las nuevas.
    function test_con_todo_a_medias() public {
        address[] memory a = new address[](3);
        uint256[] memory c = new uint256[](3);
        (a[0], a[1], a[2], c[0], c[1], c[2]) = (gente[0], gente[1], gente[2], 8 * U, 8 * U, 1e18);
        _semanas(2, a, c, makeAddr("otro"));
        _pasan(GENESIS + 549 * DIA);
        vm.prank(gente[2]);
        liq.aspirar(0);
        vm.prank(gente[1]);
        liq.aspirar(1);
        _acepta(gente[4]);
        Liquidador.Accion memory n = _accion(address(liq), abi.encodeCall(liq.nombrar, (8, _titular(8), gente[4])), "n");
        bytes32 idn = _programar(n, SEIS);
        bytes32 idb = _programar(_accion(address(moneda), abi.encodeCall(moneda.burn, (1)), "b"), SEIS);
        vm.warp(block.timestamp + 7 * DIA);
        uint32 e = moneda.proximaEpoca();
        _publicar(_informe(e, 1, 0, "raiz"), SEIS);
        Liquidador.Relevo memory r = _nueve("nuevo");
        address[] memory una = new address[](1);
        una[0] = gente[0];
        (address[] memory l, bytes[] memory f) = _todas(r, una);
        bytes32 foto = _foto();
        liq.relevar(r, l, f);
        assertEq(_foto(), foto, "con menos de la mitad no se mueve nada");
        address[] memory dos = new address[](2);
        (dos[0], dos[1]) = (gente[0], gente[1]);
        (l, f) = _todas(r, dos);
        vm.prank(gente[7]);
        liq.relevar(r, l, f);
        for (uint256 i; i < 9; ++i) {
            assertEq(_titular(i), r.nuevos[i]);
            (address quien,) = liq.aspirante(i);
            assertEq(quien, address(0));
        }
        vm.expectRevert(Liquidador.SinAspirante.selector);
        liq.ocupar(0);
        vm.expectRevert(Liquidador.OtroTitular.selector);
        fondo.execute(n.destino, 0, n.datos, 0, n.sal);
        _vetar(TRES);
        _vetarAccion(idn, TRES);
        _vetarAccion(idb, 0x1c0);
        _publicar(_informe(e, 1, 0, "otra"), SEIS);
        _finalizar();
        // Quien había pedido la silla queda libre para pedir otra cuando toque; hoy no hay ninguna.
        vm.prank(gente[1]);
        vm.expectRevert(Liquidador.SillaOcupada.selector);
        liq.aspirar(1);
    }

    uint256[3][3] sumado; // propuesta y quien entrega
    address[3][3] ultimaCuenta;
    mapping(uint256 => Liquidador.Relevo) prop;
    uint256 azar;

    function _r(uint256 n) private returns (uint256) {
        azar = uint256(keccak256(abi.encode(azar)));
        return azar % n;
    }

    /// Al azar: gente que cobra cantidades distintas y firma lo que le ponen delante; quien entrega mezcla propuestas, trozos y
    /// cuentas. Solo cambia algo cuando las cuentas distintas que ha entregado esa misma persona para esa misma propuesta suman más de
    /// la mitad. Con menos no cambia ni una silla, ni el número de relevos, ni una petición, ni lo que hubiera pendiente.
    /// forge-config: default.fuzz.runs = 150
    function testFuzz_solo_manda_mas_de_la_mitad(uint256 semilla) public {
        azar = semilla;
        address[] memory a = new address[](8);
        uint256[] memory c = new uint256[](8);
        for (uint256 e; e < 3; ++e) {
            for (uint256 i; i < 8; ++i) {
                (a[i], c[i]) = (gente[i], 1 + _r(2 * U));
            }
            _semanas(1, a, c, makeAddr("otro"));
        }
        _pasan(GENESIS + 548 * DIA);
        (prop[0], prop[1], prop[2]) = (_nueve("p"), _nueve("q"), _nueve("p"));
        prop[2].caduca += 1;
        a = _orden(a);
        for (uint256 paso; paso < 40; ++paso) {
            _entrega(a, _r(3), _r(3));
        }
    }

    function _entrega(address[] memory l, uint256 k, uint256 q) private {
        uint256 desde = _r(8);
        uint256 n = 1 + _r(3);
        if (desde + n > 8) n = 8 - desde;
        address[] memory x = new address[](n);
        bytes[] memory y = new bytes[](n);
        bytes32 h = liq.resumenRelevo(prop[k]);
        uint256 mas;
        for (uint256 i; i < n; ++i) {
            x[i] = l[desde + i];
            y[i] = _firma(x[i], h);
            mas += caja.ganado(x[i]);
        }
        uint32 antes = liq.relevos();
        bytes32 sillas = _foto();
        vm.prank(gente[q]);
        (bool bien,) = address(liq).call(abi.encodeCall(liq.relevar, (prop[k], x, y)));
        assertEq(bien, uint160(x[0]) > uint160(ultimaCuenta[k][q]), "falla si, y solo si, alguna ya estaba contada");
        if (!bien) {
            assertEq(_foto(), sillas);
            return;
        }
        sumado[k][q] += mas;
        ultimaCuenta[k][q] = x[n - 1];
        bool toca = sumado[k][q] * 40 > moneda.acunado() * 17;
        assertEq(liq.relevos(), toca ? antes + 1 : antes, "relevo sin mayoria, o mayoria sin relevo");
        if (!toca) {
            assertEq(_foto(), sillas);
            return;
        }
        assertEq(_titular(3), prop[k].nuevos[3]);
        delete sumado;
        delete ultimaCuenta;
    }

    function _foto() private view returns (bytes32 h) {
        for (uint256 i; i < 9; ++i) {
            (address q, uint40 ha, uint40 v, bool m) = liq.asiento(i);
            (address p, uint40 d) = liq.aspirante(i);
            h = keccak256(abi.encode(h, q, ha, v, m, p, d));
        }
        (, uint256 n) = liq.cambios(0, 0);
        h = keccak256(abi.encode(h, n, liq.relevos()));
    }
}
