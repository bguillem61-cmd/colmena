// SPDX-License-Identifier: Apache-2.0
pragma solidity 0.8.39;

import {Test} from "forge-std/Test.sol";
import {Boveda} from "../src/Boveda.sol";
import {Caja} from "../src/Caja.sol";
import {Fondo} from "../src/Fondo.sol";
import {Liquidador} from "../src/Liquidador.sol";
import {Moneda} from "../src/Moneda.sol";

/// @dev El mismo árbol que @openzeppelin/merkle-tree e interno/merkle: hojas ordenadas por su resumen, al final.
library Arbol {
    function hoja(uint32 e, address cuenta, uint256 nuevas, uint256 uso) internal pure returns (bytes32) {
        return keccak256(bytes.concat(keccak256(abi.encode(e, cuenta, nuevas, uso))));
    }

    function par(bytes32 a, bytes32 b) internal pure returns (bytes32) {
        return a < b ? keccak256(abi.encodePacked(a, b)) : keccak256(abi.encodePacked(b, a));
    }

    function construir(bytes32[] memory hojas) internal pure returns (bytes32[] memory nodos) {
        uint256 n = hojas.length;
        bytes32[] memory orden = new bytes32[](n);
        for (uint256 i; i < n; ++i) {
            uint256 j = i;
            for (; j > 0 && orden[j - 1] > hojas[i]; --j) {
                orden[j] = orden[j - 1];
            }
            orden[j] = hojas[i];
        }
        nodos = new bytes32[](2 * n - 1);
        for (uint256 i; i < n; ++i) {
            nodos[2 * n - 2 - i] = orden[i];
        }
        for (uint256 i = n - 1; i > 0; --i) {
            nodos[i - 1] = par(nodos[2 * i - 1], nodos[2 * i]);
        }
    }

    function prueba(bytes32[] memory nodos, bytes32 h) internal pure returns (bytes32[] memory p) {
        uint256 k = nodos.length - 1;
        while (nodos[k] != h) --k;
        uint256 pasos;
        for (uint256 x = k; x > 0; x = (x - 1) / 2) {
            ++pasos;
        }
        p = new bytes32[](pasos);
        for (uint256 i; i < pasos; ++i) {
            p[i] = nodos[k % 2 == 0 ? k - 1 : k + 1];
            k = (k - 1) / 2;
        }
    }
}

/// @dev Lo común a todas las pruebas: despliegue, firmas, árboles y el camino entero de un pago.
abstract contract Base is Test {
    uint256 constant AHORA = 1_800_000_000;
    uint256 constant TODAS = 0x1ff;
    uint256 constant SEIS = 0x3f;
    uint256 constant TRES = 0x7;
    uint256 constant OCHO = 0xff;
    uint40 constant SIEMPRE = type(uint40).max; // para las acciones de las pruebas a las que les da igual cuándo caducan

    bytes32 constant TIPO_TRANSFERENCIA = keccak256(
        "TransferWithAuthorization(address from,address to,uint256 value,uint256 validAfter,uint256 validBefore,bytes32 nonce)"
    );

    struct Pago {
        address cuenta;
        uint256 nuevas;
        uint256 uso;
    }

    Liquidador liq;
    Moneda moneda;
    Caja caja;
    Boveda boveda;
    Fondo fondo;

    uint256 DIA = 86400;
    uint256 GENESIS;
    address empresa = makeAddr("empresa");
    address cualquiera = makeAddr("cualquiera");
    mapping(address => uint256) claveDe;

    /// La empresa anuncia que la moneda se abre dentro de 7 DIA.
    function _anunciarApertura() internal {
        vm.prank(empresa);
        moneda.abrir();
    }

    function _persona(string memory nombre) internal returns (address quien) {
        uint256 clave;
        (quien, clave) = makeAddrAndKey(nombre);
        claveDe[quien] = clave;
    }

    function _trabajador(uint256 i) internal returns (address) {
        return _persona(string.concat("trabajador", vm.toString(i)));
    }

    function _nueve() internal returns (address[9] memory a) {
        for (uint256 i; i < 9; ++i) {
            a[i] = _persona(string.concat("silla", vm.toString(i)));
        }
    }

    /// `finDias` = 0: moneda normal, abierta desde que nace. Si no, ensayo que termina esos DIA después del comienzo.
    function _desplegar(uint256 dia, uint256 finDias) internal {
        _desplegar(dia, finDias, 0);
    }

    /// Si `aperturaDias` no es 0, nace cerrada y se abre sola esos DIA después del comienzo.
    function _desplegar(uint256 dia, uint256 finDias, uint256 aperturaDias) internal {
        vm.chainId(42161);
        if (block.timestamp < AHORA) vm.warp(AHORA);
        DIA = dia;
        GENESIS = block.timestamp;
        uint256 fin = finDias == 0 ? 0 : GENESIS + finDias * dia;
        uint256 maxima = aperturaDias == 0 ? 0 : GENESIS + aperturaDias * dia;
        _usar(new Liquidador("MONEDA DE PRUEBA", "PRUEBA", empresa, _nueve(), GENESIS, dia, fin, maxima));
    }

    function _usar(Liquidador l) internal {
        liq = l;
        moneda = l.MONEDA();
        caja = l.CAJA();
        boveda = l.BOVEDA();
        fondo = l.FONDO();
    }

    // ------------------------------------------------------------ firmas

    function _firma(address quien, bytes32 resumen) internal view returns (bytes memory) {
        (uint8 v, bytes32 r, bytes32 s) = vm.sign(claveDe[quien], resumen);
        return abi.encodePacked(r, s, v);
    }

    /// Firmas de las sillas cuyo bit está a 1 en `mascara`, cada una con la clave de su titular de ahora.
    function _firmas(bytes32 resumen, uint256 mascara) internal view returns (bytes[] memory f) {
        f = new bytes[](9);
        for (uint256 i; i < 9; ++i) {
            if (mascara >> i & 1 == 0) continue;
            (address quien,,,) = liq.asiento(i);
            f[i] = _firma(quien, resumen);
        }
    }

    function _autorizacion(address de, address a, uint256 v, uint256 desde, uint256 hasta, bytes32 numero)
        internal
        view
        returns (bytes memory)
    {
        return _firma(de, _resumenTransferencia(moneda, de, a, v, desde, hasta, numero));
    }

    function _resumenTransferencia(
        Moneda m,
        address de,
        address a,
        uint256 v,
        uint256 desde,
        uint256 hasta,
        bytes32 numero
    ) internal view returns (bytes32) {
        (, string memory nombre, string memory version, uint256 cadena, address contrato,,) = m.eip712Domain();
        bytes32 dominio = keccak256(
            abi.encode(
                keccak256("EIP712Domain(string name,string version,uint256 chainId,address verifyingContract)"),
                keccak256(bytes(nombre)),
                keccak256(bytes(version)),
                cadena,
                contrato
            )
        );
        bytes32 datos = keccak256(abi.encode(TIPO_TRANSFERENCIA, de, a, v, desde, hasta, numero));
        return keccak256(abi.encodePacked(hex"1901", dominio, datos));
    }

    // ------------------------------------------------------------ informes

    function _informe(uint32 e, uint256 u, uint256 uso, bytes32 raiz)
        internal
        pure
        returns (Liquidador.Informe memory)
    {
        return Liquidador.Informe({epoca: e, u: u, uso: uso, raiz: raiz, datos: keccak256("datos"), firme: false});
    }

    /// Avanza, si hace falta, hasta el primer instante en que la época se puede publicar.
    function _madurar(uint256 e) internal {
        uint256 t = moneda.inicioDeEpoca(e + 1) + 30 * DIA;
        if (block.timestamp < t) vm.warp(t);
    }

    function _publicar(Liquidador.Informe memory r, uint256 mascara) internal {
        bytes[] memory f = _firmas(liq.resumenInforme(r), mascara);
        vm.prank(cualquiera);
        liq.publicar(r, f);
    }

    function _vetar(uint256 mascara) internal {
        bytes[] memory f = _firmas(liq.resumenVeto(), mascara);
        vm.prank(cualquiera);
        liq.vetar(f);
    }

    function _finalizar() internal {
        (,, uint40 fin) = liq.pendiente();
        if (block.timestamp < fin) vm.warp(fin);
        vm.prank(cualquiera);
        liq.finalizar();
    }

    function _cobros(uint32 e, Pago[] memory p) internal pure returns (Caja.Cobro[] memory c, bytes32 raiz) {
        bytes32[] memory h = new bytes32[](p.length);
        for (uint256 i; i < p.length; ++i) {
            h[i] = Arbol.hoja(e, p[i].cuenta, p[i].nuevas, p[i].uso);
        }
        bytes32[] memory nodos = Arbol.construir(h);
        c = new Caja.Cobro[](p.length);
        for (uint256 i; i < p.length; ++i) {
            c[i] = Caja.Cobro(e, p[i].cuenta, p[i].nuevas, p[i].uso, Arbol.prueba(nodos, h[i]));
        }
        raiz = nodos[0];
    }

    /// Camino entero de una época: madura, se publica con 6 firmas, pasa la ventana, se finaliza y se cobra todo.
    function _pagarEpoca(uint32 e, uint256 u, uint256 uso, Pago[] memory p) internal returns (Caja.Cobro[] memory c) {
        bytes32 raiz;
        (c, raiz) = _cobros(e, p);
        _madurar(e);
        _publicar(_informe(e, u, uso, raiz), SEIS);
        _finalizar();
        vm.prank(cualquiera);
        caja.cobrar(c);
    }

    /// Reparte 17u a partes iguales, y lo que sobra de uno en uno, como hacen los puestos.
    function _iguales(address[] memory cuentas, uint256 u) internal pure returns (Pago[] memory p) {
        p = new Pago[](cuentas.length);
        uint256 parte = 17 * u / cuentas.length;
        uint256 sobra = 17 * u % cuentas.length;
        for (uint256 i; i < cuentas.length; ++i) {
            p[i] = Pago(cuentas[i], parte + (i < sobra ? 1 : 0), 0);
        }
    }

    function _uno(address cuenta, uint256 nuevas, uint256 uso) internal pure returns (Pago[] memory p) {
        p = new Pago[](1);
        p[0] = Pago(cuenta, nuevas, uso);
    }

    /// Da monedas a una cuenta de la única forma que existe: pagándole una época.
    function _ganar(address cuenta, uint256 u) internal returns (uint256) {
        _pagarEpoca(moneda.proximaEpoca(), u, 0, _uno(cuenta, 17 * u, 0));
        return 17 * u;
    }

    // ------------------------------------------------------------ acciones del Fondo

    function _accion(address destino, bytes memory datos, bytes32 sal)
        internal
        pure
        returns (Liquidador.Accion memory)
    {
        return Liquidador.Accion({destino: destino, valor: 0, datos: datos, sal: sal, firme: false, caduca: SIEMPRE});
    }

    function _programar(Liquidador.Accion memory a, uint256 mascara) internal returns (bytes32) {
        bytes[] memory f = _firmas(liq.resumenAccion(a), mascara);
        vm.prank(cualquiera);
        return liq.programar(a, f);
    }

    function _resumenVetoDe(bytes32 id) internal view returns (bytes32) {
        bytes32 dominio = keccak256(
            abi.encode(
                keccak256("EIP712Domain(string name,string version,uint256 chainId,address verifyingContract)"),
                keccak256("Liquidador"),
                keccak256("1"),
                block.chainid,
                address(liq)
            )
        );
        return keccak256(abi.encodePacked(hex"1901", dominio, keccak256(abi.encode(keccak256("Veto(bytes32 id)"), id))));
    }

    function _vetarAccion(bytes32 id, uint256 mascara) internal {
        bytes[] memory f = _firmas(_resumenVetoDe(id), mascara);
        vm.prank(cualquiera);
        liq.vetarAccion(id, f);
    }

    function _ejecutar(Liquidador.Accion memory a) internal {
        vm.prank(cualquiera);
        fondo.execute(a.destino, a.valor, a.datos, 0, a.sal);
    }

    /// Programa con 6 firmas, espera los 7 DIA y ejecuta.
    function _porElFondo(address destino, bytes memory datos, bytes32 sal) internal {
        Liquidador.Accion memory a = _accion(destino, datos, sal);
        _programar(a, SEIS);
        vm.warp(block.timestamp + 7 * DIA);
        _ejecutar(a);
    }

    /// Una cuenta sin silla dice que acepta que la nombren.
    function _acepta(address quien) internal {
        vm.prank(quien);
        liq.presente();
    }

    /// El dueño de la silla `i` da señales.
    function _presente(uint256 i) internal {
        vm.prank(_titular(i));
        liq.presente();
    }

    /// Dan señales los de las sillas de `desde` a `hasta`, sin contar esta.
    function _vivas(uint256 desde, uint256 hasta) internal {
        for (uint256 i = desde; i < hasta; ++i) {
            _presente(i);
        }
    }

    function _titular(uint256 i) internal view returns (address quien) {
        (quien,,,) = liq.asiento(i);
    }
}
