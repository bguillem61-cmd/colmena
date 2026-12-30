// SPDX-License-Identifier: Apache-2.0
pragma solidity 0.8.39;

import {IAccessControl} from "@openzeppelin/contracts/access/IAccessControl.sol";
import {Boveda} from "../src/Boveda.sol";
import {Caja} from "../src/Caja.sol";
import {Fondo} from "../src/Fondo.sol";
import {Liquidador} from "../src/Liquidador.sol";
import {Moneda} from "../src/Moneda.sol";
import {Registro} from "../src/Registro.sol";
import {Base} from "./Base.sol";

/// @dev Toda función que cambia algo, llamada por todo el que no debe, con datos que para quien sí debe funcionan.
/// Así un control de permisos escrito al revés no puede pasar desapercibido.
contract PermisosTest is Base {
    Registro registro;
    address despliega;
    address trabajador;
    address[] intrusos;

    function setUp() public {
        vm.chainId(42161);
        vm.warp(AHORA);
        GENESIS = AHORA;
        despliega = _persona("despliega");
        empresa = _persona("empresa");
        trabajador = _persona("trabajador");
        address[9] memory sillas = _nueve();
        vm.startPrank(despliega, despliega);
        _usar(new Liquidador("X", "X", empresa, sillas, AHORA, DIA, 0, AHORA + 365 * DIA));
        registro = new Registro(address(fondo));
        vm.stopPrank();
        _ganar(trabajador, 100e18);
        intrusos = [
            cualquiera,
            despliega,
            empresa,
            trabajador,
            sillas[0],
            sillas[8],
            address(0),
            address(this),
            address(moneda),
            address(caja),
            address(boveda),
            address(registro),
            address(fondo),
            address(liq)
        ];
    }

    /// Nadie salvo `bueno` puede hacer la llamada; `bueno`, sí.
    function _solo(address bueno, address contrato, bytes memory datos, bytes memory motivo) private {
        uint256 foto = vm.snapshotState();
        for (uint256 i; i < intrusos.length; ++i) {
            if (intrusos[i] == bueno) continue;
            vm.prank(intrusos[i], intrusos[i]);
            (bool bien, bytes memory r) = contrato.call(datos);
            assertFalse(bien, "un intruso ha podido");
            if (motivo.length == 0) {
                assertEq(
                    r,
                    abi.encodeWithSelector(
                        IAccessControl.AccessControlUnauthorizedAccount.selector, intrusos[i], _papel(datos)
                    )
                );
            } else {
                assertEq(r, motivo);
            }
        }
        if (bueno != address(0)) {
            vm.prank(bueno);
            (bool bien,) = contrato.call(datos);
            assertTrue(bien, "quien debe poder no ha podido");
        }
        vm.revertToState(foto);
    }

    function _papel(bytes memory datos) private view returns (bytes32) {
        bytes4 s = bytes4(datos);
        if (s == fondo.schedule.selector || s == fondo.scheduleBatch.selector) return fondo.PROPOSER_ROLE();
        if (s == fondo.cancel.selector) return fondo.CANCELLER_ROLE();
        return fondo.DEFAULT_ADMIN_ROLE();
    }

    function test_solo_el_liquidador_crea_monedas() public {
        vm.warp(moneda.inicioDeEpoca(2));
        _solo(
            address(liq),
            address(moneda),
            abi.encodeCall(moneda.acunar, (1, 1)),
            abi.encodeWithSelector(Moneda.NoAutorizado.selector)
        );
    }

    function test_solo_la_empresa_abre_la_moneda() public {
        _solo(
            empresa,
            address(moneda),
            abi.encodeCall(moneda.abrir, ()),
            abi.encodeWithSelector(Moneda.NoAutorizado.selector)
        );
    }

    function test_solo_el_liquidador_abre_epocas() public {
        _solo(
            address(liq),
            address(caja),
            abi.encodeCall(caja.abrirEpoca, (1, "raiz", 0, 0)),
            abi.encodeWithSelector(Caja.NoAutorizado.selector)
        );
    }

    function test_solo_el_fondo_nombra() public {
        _acepta(cualquiera);
        _solo(
            address(fondo),
            address(liq),
            abi.encodeCall(liq.nombrar, (8, _titular(8), cualquiera)),
            abi.encodeWithSelector(Liquidador.NoAutorizado.selector)
        );
    }

    function test_solo_el_fondo_aprueba() public {
        _solo(
            address(fondo),
            address(registro),
            abi.encodeCall(registro.aprobar, ("modelo", "resumen", "https://ejemplo.org/m")),
            abi.encodeWithSelector(Registro.NoAutorizado.selector)
        );
    }

    function test_solo_el_liquidador_propone_y_cancela_en_el_fondo() public {
        _solo(
            address(liq),
            address(fondo),
            abi.encodeCall(fondo.schedule, (address(moneda), 0, "", 0, "sal", 7 * DIA)),
            ""
        );
        address[] memory d = new address[](1);
        _solo(
            address(liq),
            address(fondo),
            abi.encodeCall(fondo.scheduleBatch, (d, new uint256[](1), new bytes[](1), 0, "sal", 7 * DIA)),
            ""
        );
        Liquidador.Accion memory a = _accion(address(moneda), abi.encodeCall(moneda.burn, (1)), "sal");
        bytes32 id = _programar(a, SEIS);
        _solo(address(liq), address(fondo), abi.encodeCall(fondo.cancel, (id)), "");
    }

    /// Ni el propio Fondo, ni el Liquidador, ni nadie.
    function test_nadie_da_ni_quita_papeles_ni_cambia_el_plazo() public {
        bytes32[4] memory papeles = [bytes32(0), fondo.PROPOSER_ROLE(), fondo.CANCELLER_ROLE(), fondo.EXECUTOR_ROLE()];
        for (uint256 i; i < 4; ++i) {
            _solo(address(0), address(fondo), abi.encodeCall(fondo.grantRole, (papeles[i], cualquiera)), "");
            _solo(address(0), address(fondo), abi.encodeCall(fondo.revokeRole, (papeles[i], address(liq))), "");
        }
        _solo(
            address(0),
            address(fondo),
            abi.encodeCall(fondo.updateDelay, (0)),
            abi.encodeWithSelector(Fondo.PlazoFijo.selector)
        );
    }

    /// Quien no tiene silla puede llamar a `presente`, pero no toca ninguna.
    function test_solo_una_silla_da_senales_de_vida() public {
        for (uint256 i; i < intrusos.length; ++i) {
            vm.warp(block.timestamp + 1);
            bytes32 antes = _sillas();
            bool esSilla = intrusos[i] == _titular(0) || intrusos[i] == _titular(8);
            _acepta(intrusos[i]);
            assertEq(_sillas() != antes, esSilla);
        }
    }

    function _sillas() private view returns (bytes32 h) {
        for (uint256 i; i < 9; ++i) {
            (address quien, uint40 hasta, uint40 vivo, bool merito) = liq.asiento(i);
            h = keccak256(abi.encode(h, quien, hasta, vivo, merito));
        }
    }

    /// Lo que cualquiera puede llamar no obedece a quien llama: sin firmas, sin plazo o sin hoja, falla igual.
    function test_lo_abierto_no_se_fia_de_quien_llama() public {
        Liquidador.Informe memory r = _informe(1, 1, 0, "raiz");
        Liquidador.Accion memory a = _accion(address(moneda), abi.encodeCall(moneda.transfer, (cualquiera, 1)), "s");
        Caja.Cobro[] memory c = new Caja.Cobro[](1);
        c[0] = Caja.Cobro(0, cualquiera, 1, 0, new bytes32[](0));
        bytes[] memory f = new bytes[](9);
        _madurar(1);
        for (uint256 i; i < intrusos.length; ++i) {
            vm.startPrank(intrusos[i]);
            vm.expectRevert(abi.encodeWithSelector(Liquidador.FaltanFirmas.selector, 0, 6));
            liq.publicar(r, f);
            vm.expectRevert(Liquidador.NadaPendiente.selector);
            liq.vetar(f);
            vm.expectRevert(Liquidador.NadaPendiente.selector);
            liq.finalizar();
            vm.expectRevert(abi.encodeWithSelector(Liquidador.FaltanFirmas.selector, 0, 6));
            liq.programar(a, f);
            vm.expectRevert(Liquidador.AccionDesconocida.selector);
            liq.vetarAccion("nada", f);
            vm.expectRevert(Liquidador.SinAspirante.selector);
            liq.ocupar(0);
            vm.expectRevert(abi.encodeWithSelector(Caja.PruebaInvalida.selector, 0));
            caja.cobrar(c);
            vm.expectRevert(Boveda.NadaQueLiberar.selector);
            boveda.liberar();
            boveda.anotar();
            vm.expectRevert();
            fondo.execute(a.destino, a.valor, a.datos, 0, a.sal);
            vm.stopPrank();
        }
        assertEq(moneda.balanceOf(cualquiera), 0);
    }

    // ------------------------------------------------------------ que no falte ninguna

    /// Lista de todas las funciones que cambian algo. Si aparece una nueva sin clasificar, esta prueba falla.
    function test_no_hay_funciones_sin_clasificar() public view {
        string[] memory e = new string[](7);
        e[0] = "acunar"; // solo Liquidador
        e[6] = "abrir"; // solo la empresa, una vez
        e[1] = "approve"; // lo propio
        e[2] = "burn"; // lo propio
        e[3] = "transfer"; // lo propio
        e[4] = "transferFrom"; // con permiso
        e[5] = "transferWithAuthorization"; // con firma
        _comparar("Moneda", e);

        e = new string[](2);
        e[0] = "abrirEpoca"; // solo Liquidador
        e[1] = "cobrar"; // con prueba; paga a la cuenta de la hoja
        _comparar("Caja", e);

        e = new string[](2);
        e[0] = "anotar"; // cualquiera, sin efecto si no hay nada nuevo
        e[1] = "liberar"; // cualquiera; paga solo a la empresa
        _comparar("Boveda", e);

        e = new string[](10);
        e[0] = "aspirar"; // con mérito
        e[1] = "finalizar"; // pasada la ventana
        e[2] = "nombrar"; // solo Fondo
        e[3] = "ocupar"; // pasados 7 DIA
        e[4] = "presente"; // lo propio: señal de vida, o aceptar un nombramiento
        e[5] = "programar"; // con firmas
        e[6] = "publicar"; // con firmas
        e[7] = "relevar"; // con las firmas de la mayoría del trabajo
        e[8] = "vetar"; // con firmas
        e[9] = "vetarAccion"; // con firmas
        _comparar("Liquidador", e);

        e = new string[](3);
        e[0] = "anunciar"; // lo propio
        e[1] = "aprobar"; // solo Fondo
        e[2] = "retirar"; // lo propio
        _comparar("Registro", e);

        e = new string[](12);
        e[0] = "cancel"; // solo Liquidador
        e[1] = "execute"; // cualquiera, pasados 7 DIA
        e[2] = "executeBatch"; // nunca hay lotes propuestos
        e[3] = "grantRole"; // nadie
        e[4] = "onERC1155BatchReceived"; // solo contesta
        e[5] = "onERC1155Received"; // solo contesta
        e[6] = "onERC721Received"; // solo contesta
        e[7] = "renounceRole"; // lo propio
        e[8] = "revokeRole"; // nadie
        e[9] = "schedule"; // solo Liquidador
        e[10] = "scheduleBatch"; // solo Liquidador, que nunca lo usa
        e[11] = "receive"; // recibir éter
        _comparar("Fondo", e);
    }

    function _comparar(string memory contrato, string[] memory esperadas) private view {
        string memory json = vm.readFile(string.concat("abi/", contrato, ".json"));
        uint256 halladas;
        for (uint256 i;; ++i) {
            string memory p = string.concat("$[", vm.toString(i), "]");
            if (!vm.keyExistsJson(json, p)) break;
            string memory tipo = vm.parseJsonString(json, string.concat(p, ".type"));
            bool recibe = _igual(tipo, "receive") || _igual(tipo, "fallback");
            if (!recibe && !_igual(tipo, "function")) continue;
            string memory muta = vm.parseJsonString(json, string.concat(p, ".stateMutability"));
            if (_igual(muta, "view") || _igual(muta, "pure")) continue;
            string memory nombre = recibe ? tipo : vm.parseJsonString(json, string.concat(p, ".name"));
            bool esta;
            for (uint256 k; k < esperadas.length; ++k) {
                esta = esta || _igual(esperadas[k], nombre);
            }
            assertTrue(esta, string.concat(contrato, ": funcion sin clasificar: ", nombre));
            ++halladas;
        }
        assertEq(halladas, esperadas.length, contrato);
    }

    function _igual(string memory a, string memory b) private pure returns (bool) {
        return keccak256(bytes(a)) == keccak256(bytes(b));
    }

    /// Lo guardado en abi/ es exactamente lo que se compila. Si falla: ./exportar.sh
    function test_lo_exportado_esta_al_dia() public view {
        _alDia("Moneda", type(Moneda).creationCode);
        _alDia("Caja", type(Caja).creationCode);
        _alDia("Boveda", type(Boveda).creationCode);
        _alDia("Fondo", type(Fondo).creationCode);
        _alDia("Liquidador", type(Liquidador).creationCode);
        _alDia("Registro", type(Registro).creationCode);
    }

    function _alDia(string memory contrato, bytes memory codigo) private view {
        string memory guardado = vm.trim(vm.readFile(string.concat("abi/", contrato, ".bin")));
        assertEq(keccak256(vm.parseBytes(string.concat("0x", guardado))), keccak256(codigo), contrato);
    }

    /// Los límites de tamaño de la red: 24.576 bytes de código y 49.152 para crear.
    function test_caben_en_la_red() public view {
        address[6] memory c =
            [address(moneda), address(caja), address(boveda), address(fondo), address(liq), address(registro)];
        for (uint256 i; i < 6; ++i) {
            assertGt(c[i].code.length, 0);
            assertLt(c[i].code.length, 24_576);
        }
        assertLt(type(Liquidador).creationCode.length + 32 * 24, 49_152);
    }
}
