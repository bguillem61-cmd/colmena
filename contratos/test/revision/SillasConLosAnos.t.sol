// SPDX-License-Identifier: Apache-2.0
pragma solidity 0.8.39;

import {Liquidador} from "../../src/Liquidador.sol";
import {Base} from "../Base.sol";

/// @dev Quién acaba mandando con los años y cómo se sale de cada pérdida.
contract SillasConLosAnosTest is Base {
    uint256 constant U = 1e18;

    function setUp() public {
        _desplegar(86400, 0, 365);
    }

    function _siete(string memory quien) private returns (address[] memory a) {
        a = new address[](7);
        for (uint256 i; i < 7; ++i) {
            a[i] = _persona(string.concat(quien, vm.toString(i)));
        }
    }

    function _pagaUnWei(uint32 e, address[] memory a) private {
        Pago[] memory p = new Pago[](a.length + 1);
        for (uint256 i; i < a.length; ++i) {
            p[i] = Pago(a[i], 1, 0);
        }
        p[a.length] = Pago(makeAddr("resto"), 17 * U - a.length, 0);
        _pagarEpoca(e, U, 0, p);
    }

    /// LÍMITE. Quien llega a siete sillas ya no sale: quien firma las cuentas decide quién cobra. Se dan una semana más cada
    /// semana y a los demás ninguna. Diez años después siguen ahí.
    function test_limite_quien_toma_siete_sillas_decide_quien_suma_merito() public {
        address[] memory malas = _siete("mala");
        address honrada = _persona("honrada");
        uint32 e;
        for (; block.timestamp <= GENESIS + 548 * DIA; ++e) {
            address[] memory l = new address[](8);
            for (uint256 i; i < 7; ++i) {
                l[i] = malas[i];
            }
            l[7] = e == 3 ? makeAddr("suplente") : honrada; // la honrada falló una sola semana
            _pagaUnWei(e, l);
        }
        for (uint256 i; i < 7; ++i) {
            vm.prank(malas[i]);
            liq.aspirar(i);
        }
        vm.warp(block.timestamp + 7 * DIA);
        for (uint256 i; i < 7; ++i) {
            liq.ocupar(i);
        }
        // Desde aquí solo se pagan a sí mismas. Se salta casi todo para no alargar: un informe cada 26 semanas.
        for (uint256 k; k < 20; ++k) {
            for (uint256 d; d < 3; ++d) {
                vm.warp(block.timestamp + 58 * DIA);
                for (uint256 i; i < 7; ++i) {
                    vm.prank(malas[i]);
                    liq.presente();
                }
            }
            e = uint32((block.timestamp - GENESIS) / (7 * DIA)) - 6;
            _pagaUnWei(e, malas);
            for (uint256 i; i < 7; ++i) {
                vm.prank(honrada);
                try liq.aspirar(i) {
                    revert("la honrada ha podido");
                } catch {}
            }
        }
        assertGt(block.timestamp, GENESIS + 10 * 365 * DIA);
        // Las sillas 7 y 8 sí las puede ganar la honrada, pero dos firmas no vetan.
        vm.prank(honrada);
        liq.aspirar(7);
    }

    /// Lo que lo evita: siete personas de confianza, o más, que trabajen al menos 3 de cada 5 semanas y ganen algo más. Los
    /// demás se quedan sin ninguna silla mientras ellas las pidan.
    function test_siete_veteranas_de_confianza_lo_evitan() public {
        address[] memory malas = _siete("mala");
        address[] memory buenas = _siete("buena");
        uint32 e;
        for (; block.timestamp <= GENESIS + 548 * DIA; ++e) {
            Pago[] memory p = new Pago[](15);
            for (uint256 i; i < 7; ++i) {
                p[i] = Pago(malas[i], 1, 0);
                p[7 + i] = Pago(buenas[i], 2, 0);
            }
            p[14] = Pago(makeAddr("resto"), 17 * U - 21, 0);
            _pagarEpoca(e, U, 0, p);
        }
        for (uint256 i; i < 7; ++i) {
            vm.prank(malas[i]);
            liq.aspirar(i);
            vm.prank(buenas[i]);
            liq.aspirar(i); // la desplaza
        }
        vm.warp(block.timestamp + 7 * DIA);
        for (uint256 i; i < 7; ++i) {
            liq.ocupar(i);
            assertEq(_titular(i), buenas[i]);
            vm.prank(malas[i]);
            vm.expectRevert(Liquidador.SillaOcupada.selector);
            liq.aspirar(i);
        }
    }

    /// Se pierde una máquina con sus tres puestos antes del primer pago: las otras seis llaves los rehacen en 21 DIA. Con
    /// una llave menos ya no se puede hacer nada: ni pagar, ni nombrar, y nadie tiene todavía mérito para pedirlas.
    function test_una_maquina_perdida_antes_del_primer_pago_se_rehace_y_una_llave_mas_no() public {
        uint256 vivas = 0x1ff & ~uint256(0x49); // sin las sillas 0, 3 y 6, que son las del servidor «a»
        uint256[3] memory perdidas = [uint256(0), 3, 6];
        Liquidador.Accion[] memory a = new Liquidador.Accion[](3);
        uint256 t = block.timestamp;
        for (uint256 k; k < 3; ++k) {
            address nuevo = _persona(string.concat("nuevo", vm.toString(k)));
            _acepta(nuevo);
            uint256 i = perdidas[k];
            a[k] = _accion(address(liq), abi.encodeCall(liq.nombrar, (i, _titular(i), nuevo)), bytes32(k + 1));
            _programar(a[k], vivas);
        }
        for (uint256 k; k < 3; ++k) {
            vm.warp(t + 7 * (k + 1) * DIA);
            _ejecutar(a[k]);
        }
        assertEq(block.timestamp, t + 21 * DIA);
        address[] memory l = _siete("persona");
        uint256 foto = vm.snapshotState();
        _pagaUnWei(0, l);
        vm.revertToState(foto);

        // Con cinco llaves en total no hay salida de ninguna clase.
        a[0] = _accion(address(liq), abi.encodeCall(liq.nombrar, (0, _titular(0), l[0])), "otra");
        bytes[] memory f = _firmas(liq.resumenAccion(a[0]), 0x1f);
        vm.expectRevert(abi.encodeWithSelector(Liquidador.FaltanFirmas.selector, 5, 6));
        liq.programar(a[0], f);
        vm.warp(block.timestamp + 3650 * DIA);
        vm.prank(l[0]);
        vm.expectRevert(Liquidador.MeritoInsuficiente.selector);
        liq.aspirar(0);
    }

    /// LÍMITE. Quien ganó su silla por mérito no puede cambiar de llave. Si se la roban, ni las otras ocho sillas con el Fondo
    /// lo arreglan: el ladrón firma con ella hasta que caduque, y después solo la pierde ante quien tenga más mérito.
    function test_limite_una_silla_ganada_no_puede_cambiar_de_llave() public {
        address ana = _persona("ana");
        address anaNueva = _persona("ana con otra llave");
        address[] memory l = new address[](1);
        l[0] = ana;
        uint32 e;
        for (; block.timestamp <= GENESIS + 365 * DIA; ++e) {
            _pagaUnWei(e, l);
        }
        vm.prank(ana);
        liq.aspirar(0);
        vm.warp(block.timestamp + 7 * DIA);
        liq.ocupar(0);
        _acepta(anaNueva);
        Liquidador.Accion memory a = _accion(address(liq), abi.encodeCall(liq.nombrar, (0, ana, anaNueva)), "relevo");
        _programar(a, TODAS); // lo firman las nueve, también ana
        vm.warp(block.timestamp + 7 * DIA);
        vm.expectRevert(Liquidador.SillaPorMerito.selector);
        fondo.execute(a.destino, a.valor, a.datos, 0, a.sal);
    }

    /// Con el comienzo retrasado 60 DIA (lo máximo), las sillas nacen calladas para el primer pago: `vivo` cuenta desde el
    /// despliegue. Si el primer informe sale con seis firmas, las otras tres se pueden pedir en cuanto alguien cobra.
    function test_limite_con_el_comienzo_retrasado_tres_sillas_nacen_calladas() public {
        vm.warp(AHORA + 1000 * DIA);
        uint256 inicio = block.timestamp + 60 * DIA;
        _usar(new Liquidador("X", "X", empresa, _nueve(), inicio, DIA, 0, inicio + 365 * DIA));
        GENESIS = inicio;
        address[] memory malas = _siete("mala");
        _pagaUnWei(0, malas);
        for (uint256 i; i < 3; ++i) {
            vm.prank(malas[i]);
            liq.aspirar(6 + i); // el mismo día del primer pago
        }
        vm.warp(block.timestamp + 7 * DIA);
        for (uint256 i; i < 3; ++i) {
            liq.ocupar(6 + i); // tres sillas: ya pueden vetarlo todo
        }
        assertEq(block.timestamp, GENESIS + 47 * DIA);
    }
}
