// SPDX-License-Identifier: Apache-2.0
pragma solidity 0.8.39;

import {IAccessControl} from "@openzeppelin/contracts/access/IAccessControl.sol";
import {TimelockController} from "@openzeppelin/contracts/governance/TimelockController.sol";
import {Vm} from "forge-std/Vm.sol";
import {Fondo} from "../src/Fondo.sol";
import {Liquidador} from "../src/Liquidador.sol";
import {Base} from "./Base.sol";

/// @dev Destino que intenta volver a entrar en el Fondo y en el Liquidador mientras lo pagan.
contract Reentrante {
    Fondo immutable FONDO;
    Liquidador immutable LIQ;
    bytes32 constant SAL = "reentrada";
    uint256 public veces;
    bool public repetido;

    constructor(Fondo f, Liquidador l) {
        FONDO = f;
        LIQ = l;
    }

    receive() external payable {
        ++veces;
        (repetido,) = address(FONDO).call(abi.encodeCall(FONDO.execute, (address(this), msg.value, "", 0, SAL)));
        (bool otra,) = address(LIQ).call(abi.encodeCall(LIQ.nombrar, (0, address(1), address(this))));
        require(!otra);
    }
}

contract FondoTest is Base {
    address ana;
    bytes32 constant NADIE = 0;

    function setUp() public {
        _desplegar(86400, 0);
        ana = _persona("ana");
    }

    function test_no_tiene_administrador() public view {
        assertEq(fondo.DEFAULT_ADMIN_ROLE(), NADIE);
        assertEq(fondo.getRoleAdmin(fondo.PROPOSER_ROLE()), NADIE);
        assertEq(fondo.getRoleAdmin(fondo.CANCELLER_ROLE()), NADIE);
        assertEq(fondo.getRoleAdmin(fondo.EXECUTOR_ROLE()), NADIE);
        address[8] memory quienes = [
            address(fondo),
            address(liq),
            empresa,
            address(this), // quien desplegó
            tx.origin,
            address(0),
            _titular(0),
            address(moneda)
        ];
        for (uint256 i; i < quienes.length; ++i) {
            assertFalse(fondo.hasRole(NADIE, quienes[i]));
            assertEq(fondo.hasRole(fondo.PROPOSER_ROLE(), quienes[i]), quienes[i] == address(liq));
            assertEq(fondo.hasRole(fondo.CANCELLER_ROLE(), quienes[i]), quienes[i] == address(liq));
            assertEq(fondo.hasRole(fondo.EXECUTOR_ROLE(), quienes[i]), quienes[i] == address(0));
        }
        assertEq(fondo.getMinDelay(), 7 * DIA);
    }

    /// Todos los permisos que se dan al nacer, uno por uno: el de administrador se quita en el mismo momento y no hay
    /// ninguno más, para nadie.
    function test_permisos_que_se_dan_al_nacer() public {
        vm.recordLogs();
        _usar(new Liquidador("X", "X", empresa, _nueve(), block.timestamp, DIA, 0, 0));
        Vm.Log[] memory l = vm.getRecordedLogs();
        bytes32[5] memory papel = [NADIE, fondo.PROPOSER_ROLE(), fondo.CANCELLER_ROLE(), fondo.EXECUTOR_ROLE(), NADIE];
        address[5] memory quien = [address(fondo), address(liq), address(liq), address(0), address(fondo)];
        uint256 k;
        for (uint256 i; i < l.length; ++i) {
            bool da = l[i].topics[0] == IAccessControl.RoleGranted.selector;
            if (!da && l[i].topics[0] != IAccessControl.RoleRevoked.selector) continue;
            assertEq(l[i].emitter, address(fondo));
            assertEq(da, k < 4, "los cuatro primeros se dan y el ultimo se quita");
            assertEq(l[i].topics[1], papel[k]);
            assertEq(address(uint160(uint256(l[i].topics[2]))), quien[k]);
            ++k;
        }
        assertEq(k, 5);
    }

    function test_updateDelay_siempre_falla() public {
        vm.expectRevert(Fondo.PlazoFijo.selector);
        fondo.updateDelay(0);
        vm.prank(address(fondo));
        vm.expectRevert(Fondo.PlazoFijo.selector);
        fondo.updateDelay(0);
        vm.prank(address(liq));
        vm.expectRevert(Fondo.PlazoFijo.selector);
        fondo.updateDelay(100 * DIA);
        assertEq(fondo.getMinDelay(), 7 * DIA);
    }

    /// Seis llaves robadas y una semana sin mirar no bastan para quedarse con el Fondo para siempre.
    function test_no_puede_cambiarse_a_si_mismo() public {
        bytes32 proponer = fondo.PROPOSER_ROLE();
        bytes[4] memory golpes = [
            abi.encodeCall(fondo.updateDelay, (0)),
            abi.encodeCall(fondo.grantRole, (NADIE, ana)),
            abi.encodeCall(fondo.grantRole, (proponer, ana)),
            abi.encodeCall(fondo.revokeRole, (proponer, address(liq)))
        ];
        for (uint256 i; i < golpes.length; ++i) {
            Liquidador.Accion memory a = _accion(address(fondo), golpes[i], bytes32(i + 1));
            _programar(a, TODAS);
            vm.warp(block.timestamp + 7 * DIA);
            vm.expectRevert(
                i == 0
                    ? abi.encodeWithSelector(Fondo.PlazoFijo.selector)
                    : abi.encodeWithSelector(
                        IAccessControl.AccessControlUnauthorizedAccount.selector, address(fondo), NADIE
                    )
            );
            fondo.execute(a.destino, a.valor, a.datos, 0, a.sal);
        }
        // Renunciar solo afecta a quien llama, y el Fondo no tiene nada a lo que renunciar.
        _porElFondo(address(fondo), abi.encodeCall(fondo.renounceRole, (proponer, address(fondo))), "renunciar");
        assertTrue(fondo.hasRole(proponer, address(liq)));
        assertFalse(fondo.hasRole(proponer, ana));
        assertEq(fondo.getMinDelay(), 7 * DIA);
    }

    function test_paga_tras_7_dias_justos_y_una_sola_vez() public {
        _ganar(ana, 1e18);
        assertEq(moneda.balanceOf(address(fondo)), 1e18);
        Liquidador.Accion memory a =
            _accion(address(moneda), abi.encodeCall(moneda.transfer, (cualquiera, 1e18)), "pago");
        bytes32 id = _programar(a, SEIS);
        assertEq(id, fondo.hashOperation(a.destino, a.valor, a.datos, 0, a.sal));
        assertEq(fondo.getTimestamp(id), block.timestamp + 7 * DIA);

        vm.warp(block.timestamp + 7 * DIA - 1);
        vm.expectRevert();
        fondo.execute(a.destino, a.valor, a.datos, 0, a.sal);
        vm.warp(block.timestamp + 1);
        _ejecutar(a);
        assertEq(moneda.balanceOf(cualquiera), 1e18);
        assertTrue(fondo.isOperationDone(id));
        // Repetirla falla porque ya está hecha, no porque haya caducado, por mucho tiempo que pase.
        vm.warp(block.timestamp + 100 * DIA);
        vm.expectRevert(
            abi.encodeWithSelector(
                TimelockController.TimelockUnexpectedOperationState.selector,
                id,
                bytes32(1 << uint8(TimelockController.OperationState.Ready))
            )
        );
        fondo.execute(a.destino, a.valor, a.datos, 0, a.sal);
    }

    function test_nadie_propone_ni_cancela_por_su_cuenta() public {
        _ganar(ana, 1e18);
        address[5] memory quienes = [ana, empresa, _titular(0), address(fondo), address(this)];
        bytes memory robo = abi.encodeCall(moneda.transfer, (ana, 1e18));
        Liquidador.Accion memory a = _accion(address(moneda), abi.encodeCall(moneda.transfer, (cualquiera, 1)), "pago");
        bytes32 id = _programar(a, SEIS);
        for (uint256 i; i < quienes.length; ++i) {
            vm.startPrank(quienes[i]);
            vm.expectRevert(_sinPermiso(quienes[i], fondo.PROPOSER_ROLE()));
            fondo.schedule(address(moneda), 0, robo, 0, 0, 7 * DIA);
            address[] memory d = new address[](1);
            uint256[] memory v = new uint256[](1);
            bytes[] memory c = new bytes[](1);
            (d[0], c[0]) = (address(moneda), robo);
            vm.expectRevert(_sinPermiso(quienes[i], fondo.PROPOSER_ROLE()));
            fondo.scheduleBatch(d, v, c, 0, 0, 7 * DIA);
            vm.expectRevert(_sinPermiso(quienes[i], fondo.CANCELLER_ROLE()));
            fondo.cancel(id);
            vm.expectRevert();
            fondo.executeBatch(d, v, c, 0, 0);
            vm.expectRevert(_sinPermiso(quienes[i], NADIE));
            fondo.grantRole(NADIE, quienes[i]);
            vm.stopPrank();
        }
    }

    function _sinPermiso(address quien, bytes32 papel) private pure returns (bytes memory) {
        return abi.encodeWithSelector(IAccessControl.AccessControlUnauthorizedAccount.selector, quien, papel);
    }

    /// Quien cobra del Fondo vuelve a entrar para cobrar dos veces: el segundo intento falla.
    function test_reentrada() public {
        Reentrante r = new Reentrante(fondo, liq);
        vm.deal(address(fondo), 10 ether);
        Liquidador.Accion memory a = Liquidador.Accion(address(r), 1 ether, "", "reentrada", false, SIEMPRE);
        _programar(a, SEIS);
        vm.warp(block.timestamp + 7 * DIA);
        // La llamada de dentro ejecuta la operación una vez; al volver, la de fuera ve que ya está hecha y todo se anula.
        vm.expectRevert();
        fondo.execute(a.destino, a.valor, a.datos, 0, a.sal);
        assertEq(address(r).balance, 0);
        assertEq(address(fondo).balance, 10 ether);
        assertEq(r.veces(), 0);
    }

    function test_puede_guardar_y_enviar_eter() public {
        vm.deal(address(this), 1 ether);
        (bool bien,) = address(fondo).call{value: 1 ether}("");
        assertTrue(bien);
        Liquidador.Accion memory a = Liquidador.Accion(cualquiera, 0.4 ether, "", "eter", false, SIEMPRE);
        _programar(a, SEIS);
        vm.warp(block.timestamp + 7 * DIA);
        _ejecutar(a);
        assertEq(cualquiera.balance, 0.4 ether);
        assertEq(address(fondo).balance, 0.6 ether);
    }

    // ------------------------------------------------------------ leer lo anunciado

    function _igual(Liquidador.Accion memory a, Liquidador.Accion memory b) private pure {
        assertEq(a.destino, b.destino);
        assertEq(a.valor, b.valor);
        assertEq(a.datos, b.datos);
        assertEq(a.sal, b.sal);
        assertEq(a.firme, b.firme);
        assertEq(a.caduca, b.caduca);
    }

    /// Quien no pudo leer los avisos encuentra en el contrato todo lo anunciado, entero y en orden, y con ello pregunta al
    /// Fondo cómo está cada cosa. Lo vetado, lo hecho y lo caducado siguen en la lista.
    function test_lo_anunciado_se_lee_del_contrato() public {
        _ganar(ana, 1e18);
        (Liquidador.Accion[] memory l, uint256 total) = liq.acciones(0, 10);
        assertEq(total, 0);
        assertEq(l.length, 0);

        Liquidador.Accion[] memory a = new Liquidador.Accion[](4);
        a[0] = _accion(address(moneda), abi.encodeCall(moneda.transfer, (ana, 5)), "pago");
        a[1] = Liquidador.Accion(cualquiera, 0.4 ether, "", "sin datos", false, uint40(block.timestamp + 9 * DIA));
        a[2] = _accion(address(moneda), abi.encodeCall(moneda.burn, (7)), "destruir");
        a[3] = Liquidador.Accion(address(moneda), 0, a[0].datos, "confirmada", true, uint40(block.timestamp));
        bytes32[4] memory id;
        id[0] = _programar(a[0], SEIS);
        id[1] = _programar(a[1], SEIS);
        _vetarAccion(id[0], TRES);
        id[2] = _programar(a[2], SEIS);
        id[3] = _programar(a[3], OCHO);
        uint256 t = block.timestamp;
        vm.warp(t + 7 * DIA);
        _ejecutar(a[2]);

        // Una firma de menos no deja nada apuntado.
        Liquidador.Accion memory otra = _accion(address(moneda), abi.encodeCall(moneda.burn, (8)), "otra");
        bytes[] memory f = _firmas(liq.resumenAccion(otra), 0x1f);
        vm.expectRevert(abi.encodeWithSelector(Liquidador.FaltanFirmas.selector, 5, 6));
        liq.programar(otra, f);

        (l, total) = liq.acciones(0, type(uint256).max);
        assertEq(total, 4);
        assertEq(l.length, 4);
        uint256[4] memory cuando = [0, t + 7 * DIA, 1, t + 7 * DIA]; // 0: vetada; 1: hecha; si no, desde cuándo se puede
        for (uint256 i; i < 4; ++i) {
            _igual(l[i], a[i]);
            bytes32 suya = fondo.hashOperation(l[i].destino, l[i].valor, l[i].datos, 0, l[i].sal);
            assertEq(suya, id[i]);
            assertEq(fondo.getTimestamp(suya), cuando[i]);
        }
        vm.warp(t + 36 * DIA); // caducada, pero no olvidada
        (, total) = liq.acciones(0, 0);
        assertEq(total, 4);
    }

    /// Cualquier trozo que se pida es el que toca, también los que se salen.
    /// forge-config: default.fuzz.runs = 200
    function testFuzz_lo_anunciado_por_trozos(uint256 desde, uint256 n) public {
        uint256 hay = 5;
        for (uint256 i; i < hay; ++i) {
            _programar(_accion(address(moneda), abi.encodeCall(moneda.burn, (i)), bytes32(i + 1)), SEIS);
        }
        if (desde % 2 == 0) desde %= 7;
        if (n % 2 == 0) n %= 7;
        (Liquidador.Accion[] memory l, uint256 total) = liq.acciones(desde, n);
        assertEq(total, hay);
        uint256 quedan = desde >= hay ? 0 : hay - desde;
        assertEq(l.length, n < quedan ? n : quedan);
        for (uint256 i; i < l.length; ++i) {
            assertEq(l[i].sal, bytes32(desde + i + 1));
            assertEq(l[i].datos, abi.encodeCall(moneda.burn, (desde + i)));
        }
    }

    /// Una acción con muchos datos se guarda entera.
    function test_una_accion_larga_se_guarda_entera() public {
        bytes memory datos = new bytes(3001);
        for (uint256 i; i < datos.length; ++i) {
            datos[i] = bytes1(uint8(i * 7));
        }
        Liquidador.Accion memory a = _accion(cualquiera, datos, "larga");
        _programar(a, SEIS);
        (Liquidador.Accion[] memory l,) = liq.acciones(0, 1);
        _igual(l[0], a);
    }
}
