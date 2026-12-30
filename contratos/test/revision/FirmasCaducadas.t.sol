// SPDX-License-Identifier: Apache-2.0
pragma solidity 0.8.39;

import {Liquidador} from "../../src/Liquidador.sol";
import {Registro} from "../../src/Registro.sol";
import {Base} from "../Base.sol";

/// @dev Unas firmas que se reúnen para una acción del Fondo y no se llegan a enviar servían para siempre: quien las tuviera
/// las podía enviar un año después y, si eran de confirmación, nadie las podía vetar. Ahora firman también hasta cuándo
/// valen.
contract FirmasCaducadasTest is Base {
    address proveedor;
    address ana;

    function setUp() public {
        _desplegar(86400, 0);
        proveedor = _persona("proveedor");
        ana = _persona("ana");
        for (uint32 e; e < 3; ++e) {
            _madurar(e);
            _pagarEpoca(e, moneda.presupuesto(e), 0, _uno(ana, 17 * moneda.presupuesto(e), 0));
        }
    }

    /// Las sillas honradas siguen siendo las mismas nueve y firman algo todos los meses.
    function _pasan(uint256 dias) private {
        uint256 t = block.timestamp + dias * DIA;
        while (block.timestamp < t) {
            uint256 sig = block.timestamp + 30 * DIA;
            vm.warp(sig < t ? sig : t);
            _vivas(0, 9);
        }
    }

    function _conPlazo(address destino, bytes memory datos, bytes32 sal, uint256 dias)
        private
        view
        returns (Liquidador.Accion memory a)
    {
        a = _accion(destino, datos, sal);
        a.caduca = uint40(block.timestamp + dias * DIA);
    }

    /// El plazo va firmado, vale hasta su último segundo y no se puede alargar.
    function test_el_plazo_va_firmado_y_acaba_en_su_segundo() public {
        Liquidador.Accion memory a = _conPlazo(address(moneda), abi.encodeCall(moneda.burn, (0)), "1", 28);
        bytes[] memory f = _firmas(liq.resumenAccion(a), SEIS);
        uint256 foto = vm.snapshotState();
        vm.warp(a.caduca);
        liq.programar(a, f);
        vm.revertToState(foto);
        vm.warp(uint256(a.caduca) + 1);
        vm.expectRevert(Liquidador.FirmasCaducadas.selector);
        liq.programar(a, f);
        ++a.caduca;
        vm.expectRevert(abi.encodeWithSelector(Liquidador.FirmaInvalida.selector, 0));
        liq.programar(a, f);
        a.caduca = 0;
        vm.expectRevert(Liquidador.FirmasCaducadas.selector);
        liq.programar(a, f);
    }

    /// Firman aprobar un motor, ven que tiene un fallo y no lo envían. 280 días después, esas firmas ya no valen.
    function test_un_motor_descartado_no_vuelve() public {
        Registro r = new Registro(address(fondo));
        Liquidador.Accion memory mala =
            _conPlazo(address(r), abi.encodeCall(r.aprobar, ("motor/2", "con fallo", "v2")), "1", 28);
        bytes[] memory guardadas = _firmas(liq.resumenAccion(mala), SEIS);
        _pasan(280);
        vm.prank(cualquiera);
        vm.expectRevert(Liquidador.FirmasCaducadas.selector);
        liq.programar(mala, guardadas);
    }

    /// Un pago confirmado con ocho firmas que se acordó no enviar: quien lo iba a cobrar tampoco puede guardarlo.
    function test_un_pago_confirmado_y_descartado_no_vuelve() public {
        uint256 cuanto = moneda.balanceOf(address(fondo));
        bytes memory pago = abi.encodeCall(moneda.transfer, (proveedor, cuanto));
        _vetarAccion(_programar(_accion(address(moneda), pago, "a"), SEIS), TRES);
        Liquidador.Accion memory firme = _conPlazo(address(moneda), pago, "b", 28);
        firme.firme = true;
        bytes[] memory guardadas = _firmas(liq.resumenAccion(firme), OCHO); // y luego deciden no hacerlo
        _pasan(280);
        vm.prank(proveedor);
        vm.expectRevert(Liquidador.FirmasCaducadas.selector);
        liq.programar(firme, guardadas);
        assertEq(moneda.balanceOf(address(fondo)), cuanto);
    }

    /// Cada firma guardada servía además para fingir que una silla perdida seguía viva. Ahora, como mucho, hasta que caduca:
    /// 60 DIA después cualquiera con mérito puede pedir la silla.
    function test_firmas_viejas_no_mantienen_viva_una_silla_perdida() public {
        Liquidador.Accion[] memory a = new Liquidador.Accion[](2);
        bytes[][] memory f = new bytes[][](2);
        for (uint256 k; k < 2; ++k) {
            a[k] = _conPlazo(address(moneda), abi.encodeCall(moneda.burn, (0)), bytes32(k + 1), 28);
            f[k] = _firmas(liq.resumenAccion(a[k]), SEIS);
        }
        // Desde aquí la silla 5 no vuelve a firmar nada. Lo mejor que puede hacer quien guarda sus firmas:
        vm.warp(a[0].caduca);
        liq.programar(a[0], f[0]);
        vm.warp(block.timestamp + 60 * DIA + 1);
        vm.expectRevert(Liquidador.FirmasCaducadas.selector);
        liq.programar(a[1], f[1]);
        vm.prank(ana);
        liq.aspirar(5);
    }

    /// Antes de que caduquen, unas firmas guardadas se anulan gastando su misma `sal` con otra acción que no haga nada.
    function test_se_pueden_anular_gastando_la_sal() public {
        Liquidador.Accion memory mala = _accion(address(moneda), abi.encodeCall(moneda.transfer, (proveedor, 1)), "1");
        bytes[] memory guardadas = _firmas(liq.resumenAccion(mala), SEIS);
        _programar(_accion(address(moneda), abi.encodeCall(moneda.burn, (0)), "1"), SEIS);
        vm.expectRevert(Liquidador.SalUsada.selector);
        liq.programar(mala, guardadas);
    }

    /// Anunciaban un motor, le veían un fallo, aprobaban otro y, durante 23 DIA, cualquiera podía ejecutar la acción vieja:
    /// el Registro volvía al malo. Ahora cada cosa se aprueba una sola vez, así que la primera que se ejecuta es la que vale.
    function test_una_aprobacion_vieja_no_pisa_a_la_nueva() public {
        Registro registro = new Registro(address(fondo));
        Liquidador.Accion memory mala =
            _accion(address(registro), abi.encodeCall(registro.aprobar, ("motor/2", "con fallo", "v2")), "1");
        Liquidador.Accion memory buena =
            _accion(address(registro), abi.encodeCall(registro.aprobar, ("motor/2", "buena", "v2b")), "2");
        uint256 t = block.timestamp;
        _programar(mala, SEIS);
        vm.warp(t + 5 * DIA);
        _programar(buena, SEIS);
        vm.warp(t + 12 * DIA);
        uint256 foto = vm.snapshotState();
        _ejecutar(buena);
        uint256[2] memory momentos = [t + 12 * DIA + 1, t + 35 * DIA];
        for (uint256 i; i < 2; ++i) {
            vm.warp(momentos[i]);
            vm.expectRevert(Registro.YaAprobado.selector);
            fondo.execute(mala.destino, mala.valor, mala.datos, 0, mala.sal);
        }
        (bytes32 resumen, uint40 cuando, string memory uri) = registro.aprobado("motor/2");
        assertEq(resumen, "buena");
        assertEq(cuando, t + 12 * DIA);
        assertEq(uri, "v2b");

        // LÍMITE. Si nadie veta la mala y se ejecuta antes, queda para siempre: hay que aprobar la buena con otro número.
        vm.revertToState(foto);
        _ejecutar(mala);
        vm.expectRevert(Registro.YaAprobado.selector);
        fondo.execute(buena.destino, buena.valor, buena.datos, 0, buena.sal);
        _porElFondo(address(registro), abi.encodeCall(registro.aprobar, ("motor/3", "buena", "v3")), "3");
        (resumen,,) = registro.aprobado("motor/3");
        assertEq(resumen, "buena");
    }
}
