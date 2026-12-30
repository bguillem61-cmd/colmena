// SPDX-License-Identifier: Apache-2.0
pragma solidity 0.8.39;

import {Registro} from "../../src/Registro.sol";
import {Base} from "../Base.sol";

/// @dev LÍMITE. Apuntarse en el Registro no cuesta nada más que la comisión, y los programas leen solo los 500 primeros
/// anuncios (`maxPuertas`, interno/sillas/cadena.go). Quien apunte 500 cuentas tapa todas las puertas que lleguen después.
/// Se arregla en los programas, no en el contrato: basta con que lean todas las páginas o empiecen por las que ya conocen.
contract RegistroLlenoTest is Base {
    uint256 constant LEEN = 500;

    function test_limite_500_anuncios_falsos_tapan_las_puertas_nuevas() public {
        _desplegar(86400, 0, 365);
        Registro r = new Registro(address(fondo));
        uint256 gas = gasleft();
        for (uint256 i; i < LEEN; ++i) {
            vm.prank(address(uint160(0x1000 + i)));
            r.anunciar(bytes32(i + 1), "a.b");
        }
        gas -= gasleft();
        emit log_named_uint("gas por cada anuncio falso (sin la base de 21.000)", gas / LEEN);
        vm.prank(cualquiera);
        r.anunciar("clave buena", "puerta.ejemplo.org");
        // Lo que hace el programa: páginas de 100 hasta juntar 500.
        bool vista;
        uint256 leidas;
        uint256 total = 1;
        for (uint256 desde; desde < total && leidas < LEEN; desde += 100) {
            Registro.Anuncio[] memory l;
            (l, total) = r.pagina(desde, 100);
            for (uint256 i; i < l.length && leidas < LEEN; ++i) {
                ++leidas;
                if (l[i].quien == cualquiera) vista = true;
            }
        }
        assertEq(leidas, LEEN);
        assertFalse(vista, "la puerta buena no se ve");
        assertEq(total, LEEN + 1);
    }
}
