// SPDX-License-Identifier: Apache-2.0
pragma solidity 0.8.39;

import {Test} from "forge-std/Test.sol";
import {Manejador} from "./Manejador.sol";

abstract contract Invariantes is Test {
    Manejador m;

    function _objetivo() internal {
        bytes4[] memory s = new bytes4[](30);
        // Lo más importante sale más veces.
        s[0] = m.publicar.selector;
        s[1] = m.publicar.selector;
        s[2] = m.publicar.selector;
        s[3] = m.finalizar.selector;
        s[4] = m.finalizar.selector;
        s[5] = m.finalizar.selector;
        s[6] = m.cobrar.selector;
        s[7] = m.cobrar.selector;
        s[8] = m.recargar.selector;
        s[9] = m.enviar.selector;
        s[10] = m.permisos.selector;
        s[11] = m.destruir.selector;
        s[12] = m.anotar.selector;
        s[13] = m.liberar.selector;
        s[14] = m.programar.selector;
        s[15] = m.vetarAccion.selector;
        s[16] = m.ejecutar.selector;
        s[17] = m.regalarMerito.selector;
        s[18] = m.aspirar.selector;
        s[19] = m.aspirar.selector;
        s[20] = m.ocupar.selector;
        s[21] = m.presente.selector;
        s[22] = m.atacar.selector;
        s[23] = m.pasarTiempo.selector;
        s[24] = m.vetar.selector;
        s[25] = m.ocupar.selector;
        s[26] = m.pararLaRed.selector;
        s[27] = m.abrir.selector;
        s[28] = m.preguntar.selector;
        s[29] = m.relevar.selector;
        targetContract(address(m));
        targetSelector(FuzzSelector(address(m), s));
    }

    /// Tras cada paso, los contratos y el modelo coinciden en todo.
    function invariant_todo_cuadra() public view {
        m.comprobar();
    }

    function afterInvariant() public {
        m.cobrarTodo();
        m.comprobar();
    }

    /// Una red recién nacida.
    function _nueva() internal virtual;

    /// Varias vidas seguidas con un azar fijo, para demostrar que las pruebas llegan de verdad a todos los sitios.
    function _paseos(uint256 vidas, uint256 pasos, string[] memory cosas) internal {
        bytes4[] memory s = targetSelectors()[0].selectors;
        uint256[] memory veces = new uint256[](cosas.length);
        uint256 azar = 1;
        for (uint256 k; k < vidas; ++k) {
            _nueva();
            for (uint256 i; i < pasos; ++i) {
                azar = uint256(keccak256(abi.encode(azar)));
                (bool bien, bytes memory r) =
                    address(m).call(abi.encodeWithSelector(s[azar % s.length], uint256(keccak256(abi.encode(azar, i)))));
                if (!bien) {
                    assembly {
                        revert(add(r, 32), mload(r))
                    }
                }
                if (i % 10 == 0) m.comprobar();
            }
            for (uint256 i; i < cosas.length; ++i) {
                veces[i] += m.veces(cosas[i]);
            }
        }
        for (uint256 i; i < cosas.length; ++i) {
            emit log_named_uint(cosas[i], veces[i]);
        }
        for (uint256 i; i < cosas.length; ++i) {
            assertGt(veces[i], 0, cosas[i]);
        }
    }
}

contract InvariantesNormalTest is Invariantes {
    function setUp() public {
        _nueva();
        _objetivo();
    }

    function _nueva() internal override {
        m = new Manejador(86400, 0, 0);
    }

    function test_el_azar_llega_a_todo() public {
        string[] memory c = new string[](46);
        c[0] = "publicar";
        c[1] = "no publicar";
        c[2] = "publicar firme";
        c[3] = "vetar";
        c[4] = "no vetar";
        c[5] = "finalizar";
        c[6] = "no finalizar";
        c[7] = "cobrar";
        c[8] = "no cobrar";
        c[9] = "hoja pagada";
        c[10] = "recargar";
        c[11] = "no recargar";
        c[12] = "recargar con firma";
        c[13] = "enviar";
        c[14] = "enviar con firma";
        c[15] = "gastar permiso";
        c[16] = "destruir";
        c[17] = "liberar";
        c[18] = "programar";
        c[19] = "programar firme";
        c[20] = "vetar accion";
        c[21] = "pagar";
        c[22] = "recargar el Fondo";
        c[23] = "nombrar";
        c[24] = "no nombrar";
        c[25] = "no mandar";
        c[26] = "aspirar";
        c[27] = "aspirar a una caducada";
        c[28] = "desplazar";
        c[29] = "ocupar";
        c[30] = "no ocupar";
        c[31] = "presente";
        c[32] = "accion caducada";
        c[33] = "no permiso del Fondo";
        c[34] = "aspirar con la red parada";
        c[35] = "candidatura adelantada";
        c[36] = "no apartar";
        c[37] = "aceptar";
        c[38] = "nombrar sin permiso";
        c[39] = "candidatura caducada";
        c[40] = "firmas caducadas";
        c[41] = "entregar un relevo";
        c[42] = "no entregar un relevo";
        c[43] = "relevo sin mayoria";
        c[44] = "relevo cumplido";
        c[45] = "apoyo sin las semanas";
        _paseos(25, 200, c);
    }
}

/// @dev La moneda definitiva: nace cerrada y se abre sola a los 365 DIA, o antes si la empresa lo anuncia.
contract InvariantesCerradaTest is Invariantes {
    function setUp() public {
        _nueva();
        _objetivo();
    }

    function _nueva() internal override {
        m = new Manejador(86400, 0, 365);
    }

    function test_el_azar_llega_a_todo() public {
        string[] memory c = new string[](31);
        c[0] = "publicar";
        c[1] = "finalizar";
        c[2] = "hoja pagada";
        c[3] = "recargar";
        c[4] = "recargar con firma";
        c[5] = "destruir";
        c[6] = "enviar";
        c[7] = "no enviar";
        c[8] = "enviar con firma";
        c[9] = "no enviar con firma";
        c[10] = "dar permiso";
        c[11] = "no dar permiso";
        c[12] = "gastar permiso";
        c[13] = "no gastar permiso";
        c[14] = "liberar";
        c[15] = "no liberar";
        c[16] = "pagar";
        c[17] = "no pagar";
        c[18] = "recargar el Fondo";
        c[19] = "abrir la moneda";
        c[20] = "no abrir la moneda";
        c[21] = "anunciar con un informe pendiente";
        c[22] = "gasto destruido entero";
        c[23] = "gasto que cobra alguien";
        c[24] = "ver abierta";
        c[25] = "ver cerrada";
        c[26] = "nombrar";
        c[27] = "ocupar";
        c[28] = "relevo sin mayoria";
        c[29] = "relevo cumplido";
        c[30] = "apoyo sin las semanas";
        _paseos(25, 200, c);
    }
}

contract InvariantesEnsayoTest is Invariantes {
    function setUp() public {
        _nueva();
        _objetivo();
    }

    function _nueva() internal override {
        m = new Manejador(1800, 500, 0);
    }

    function test_el_azar_llega_a_todo() public {
        string[] memory c = new string[](11);
        c[0] = "publicar";
        c[1] = "finalizar";
        c[2] = "hoja pagada";
        c[3] = "recargar";
        c[4] = "recargar con firma";
        c[5] = "no enviar";
        c[6] = "no enviar con firma";
        c[7] = "no dar permiso";
        c[8] = "no gastar permiso";
        c[9] = "destruir";
        c[10] = "no liberar";
        _paseos(4, 150, c);
    }
}
