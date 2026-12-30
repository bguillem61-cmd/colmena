// SPDX-License-Identifier: Apache-2.0
pragma solidity 0.8.39;

import {Registro} from "../src/Registro.sol";
import {Base} from "./Base.sol";

// Copiado letra a letra de spec/CONTRATOS.md. Si un contrato se aparta de la especificación, esto deja de funcionar.

interface IMoneda {
    function CAP() external view returns (uint256);
    function GENESIS() external view returns (uint256);
    function DIA() external view returns (uint256);
    function FIN() external view returns (uint256);
    function apertura() external view returns (uint256);
    function abiertaEn(uint256 t) external view returns (bool);
    function abrir() external;
    function acunado() external view returns (uint256);
    function acunadoAntes(uint32) external view returns (uint256);
    function proximaEpoca() external view returns (uint32);
    function inicioDeEpoca(uint256 e) external view returns (uint256);
    function presupuesto(uint256 e) external view returns (uint256);
    function acunar(uint32 e, uint256 u) external;
    function cargado(address) external view returns (uint256);
    function burn(uint256 v) external;
    function transferWithAuthorization(
        address from,
        address to,
        uint256 value,
        uint256 validAfter,
        uint256 validBefore,
        bytes32 nonce,
        bytes calldata firma
    ) external;
    function authorizationState(address, bytes32) external view returns (bool);
}

interface ICaja {
    struct Cobro {
        uint32 epoca;
        address cuenta;
        uint256 nuevas;
        uint256 uso;
        bytes32[] prueba;
    }

    function abrirEpoca(uint32 e, bytes32 raiz, uint256 nuevas, uint256 uso) external;
    function cobrar(Cobro[] calldata c) external;
    function disponible() external view returns (uint256);
    function comprometido() external view returns (uint256);
    function quemaDe(uint32 e, uint256 uso) external view returns (uint256);
    function ganado(address) external view returns (uint256);
    function semanas(address) external view returns (uint32);
    function epocas(uint32) external view returns (bytes32 raiz, uint256 resto);
    function cobrada(uint32 e, address cuenta) external view returns (bool);
}

interface IRegistro {
    function anunciar(bytes32 clave, string calldata dominio) external;
    function retirar() external;
    function aprobar(bytes32 que, bytes32 sha256_, string calldata uri) external;
    function aprobado(bytes32 que) external view returns (bytes32 sha256_, uint40 cuando, string memory uri);
}

interface IBoveda {
    function anotar() external;
    function liberable() external view returns (uint256);
    function liberar() external;
    function liberado() external view returns (uint256);
}

interface ILiquidador {
    struct Informe {
        uint32 epoca;
        uint256 u;
        uint256 uso;
        bytes32 raiz;
        bytes32 datos;
        bool firme;
    }

    struct Cambio {
        uint8 silla;
        uint40 desde;
        address quien;
    }

    struct Accion {
        address destino;
        uint256 valor;
        bytes datos;
        bytes32 sal;
        bool firme;
        uint40 caduca;
    }

    struct Relevo {
        address[9] nuevos;
        uint40 caduca;
    }

    function publicar(Informe calldata r, bytes[] calldata f) external;
    function vetar(bytes[] calldata f) external;
    function finalizar() external;
    function programar(Accion calldata a, bytes[] calldata f) external returns (bytes32 id);
    function vetarAccion(bytes32 id, bytes[] calldata f) external;
    function nombrar(uint256 i, address actual, address nuevo) external;
    function presente() external;
    function aspirar(uint256 i) external;
    function ocupar(uint256 i) external;
    function resumenInforme(Informe calldata r) external view returns (bytes32);
    function resumenVeto() external view returns (bytes32);
    function resumenAccion(Accion calldata a) external view returns (bytes32);
    function asiento(uint256 i) external view returns (address quien, uint40 hasta, uint40 vivo, bool merito);
    function aspirante(uint256 i) external view returns (address quien, uint40 desde);
    function meritoDe(address cuenta) external view returns (uint256);
    function relevar(Relevo calldata r, address[] calldata cuentas, bytes[] calldata f) external;
    function relevos() external view returns (uint32);
    function semanasPedidas() external view returns (uint256);
    function resumenRelevo(Relevo calldata r) external view returns (bytes32);
    function apoyos(bytes32 resumen, address quien) external view returns (uint256 suma, address ultima);
    function cambios(uint256 desde, uint256 n) external view returns (Cambio[] memory lista, uint256 total);
    function acciones(uint256 desde, uint256 n) external view returns (Accion[] memory lista, uint256 total);
    function pendiente() external view returns (Informe memory r, bytes32 id, uint40 finVentana);
    function ultimaFinalizada() external view returns (bool hay, uint32 epoca);
    function vetos(uint32 e) external view returns (uint32);
    function MONEDA() external view returns (address);
    function CAJA() external view returns (address);
    function BOVEDA() external view returns (address);
    function FONDO() external view returns (address);
    function EMPRESA() external view returns (address);
}

/// @dev Una vida entera de la red hablando solo con las interfaces publicadas.
contract InterfazTest is Base {
    ILiquidador l;
    IMoneda m;
    ICaja c;
    IBoveda b;
    address ana;
    uint256 u;

    function test_vida_entera_por_la_interfaz_publicada() public {
        _desplegar(3, 0, 365);
        l = ILiquidador(address(liq));
        m = IMoneda(l.MONEDA());
        c = ICaja(l.CAJA());
        b = IBoveda(l.BOVEDA());
        ana = _persona("ana");
        assertEq(l.EMPRESA(), empresa);
        assertEq(l.FONDO(), address(fondo));
        assertEq(m.CAP(), 1e27);
        assertEq(m.GENESIS(), GENESIS);
        assertEq(m.DIA(), 3);
        assertEq(m.FIN(), 0);
        assertEq(m.apertura(), GENESIS + 365 * 3);
        assertFalse(m.abiertaEn(block.timestamp));
        _informes();
        uint256 llegada = block.timestamp;
        _cobro();
        _gasto();
        _acciones();
        _apertura();
        _silla();
        vm.warp(llegada + 365 * 3);
        b.anotar();
        assertEq(b.liberable(), 2 * u);
        b.liberar();
        assertEq(b.liberado(), 2 * u);
        assertEq(moneda.balanceOf(empresa), 2 * u);
        vm.expectRevert();
        m.acunar(1, 1);
        vm.expectRevert();
        c.abrirEpoca(1, "r", 0, 0);
        _registro();
    }

    function _registro() private {
        IRegistro r = IRegistro(address(new Registro(address(fondo))));
        r.anunciar("clave", "puerta.ejemplo.org");
        r.retirar();
        vm.prank(address(fondo));
        r.aprobar("motor", "resumen", "uri");
        (bytes32 resumen, uint40 cuando, string memory uri) = r.aprobado("motor");
        assertEq(resumen, "resumen");
        assertEq(cuando, block.timestamp);
        assertEq(uri, "uri");
    }

    function _informes() private {
        vm.warp(m.inicioDeEpoca(1) + 30 * m.DIA());
        u = m.presupuesto(0);
        ILiquidador.Informe memory r;
        r.u = u;
        r.uso = c.disponible();
        r.raiz = keccak256(bytes.concat(keccak256(abi.encode(uint32(0), ana, 17 * u, uint256(0)))));
        r.datos = "datos";
        l.publicar(r, _firmas(l.resumenInforme(r), SEIS));
        (ILiquidador.Informe memory p, bytes32 id, uint40 fin) = l.pendiente();
        assertEq(abi.encode(p), abi.encode(r));
        assertEq(id, l.resumenInforme(r));
        l.vetar(_firmas(l.resumenVeto(), TRES));
        assertEq(l.vetos(0), 1);
        r.firme = true;
        l.publicar(r, _firmas(l.resumenInforme(r), OCHO));
        (,, fin) = l.pendiente();
        vm.warp(fin);
        l.finalizar();
        (bool hay, uint32 ultima) = l.ultimaFinalizada();
        assertTrue(hay);
        assertEq(ultima, 0);
        assertEq(m.proximaEpoca(), 1);
        assertEq(m.acunado(), 20 * u);
        assertEq(m.acunadoAntes(0), 0);
        (bytes32 raiz, uint256 resto) = c.epocas(0);
        assertEq(raiz, r.raiz);
        assertEq(resto, 17 * u);
    }

    function _cobro() private {
        assertEq(c.comprometido(), 17 * u);
        ICaja.Cobro[] memory x = new ICaja.Cobro[](1);
        x[0] = ICaja.Cobro(0, ana, 17 * u, 0, new bytes32[](0));
        c.cobrar(x);
        assertTrue(c.cobrada(0, ana));
        assertEq(c.ganado(ana), 17 * u);
        assertEq(c.semanas(ana), 1);
        assertEq(l.meritoDe(ana), 17 * u); // con una sola época pagada todavía no cuentan las semanas
        assertEq(c.quemaDe(0, 1000), 1000);
    }

    function _apertura() private {
        vm.prank(empresa);
        m.abrir();
        uint256 desde = block.timestamp + 21;
        assertEq(m.apertura(), desde);
        vm.warp(desde);
        assertTrue(m.abiertaEn(desde));
        uint32 e = uint32((desde - GENESIS) / 21); // la época en marcha termina ya abierta
        assertEq(c.quemaDe(e, 1000), 300);
        assertEq(c.quemaDe(e - 1, 1000), desde == m.inicioDeEpoca(e) ? 300 : 1000);
        vm.prank(ana);
        moneda.transfer(cualquiera, 1);
        assertEq(moneda.balanceOf(cualquiera), 1);
    }

    function _gasto() private {
        uint256 hasta = block.timestamp + 5;
        bytes memory f = _autorizacion(ana, address(c), 100, 0, hasta, "n");
        m.transferWithAuthorization(ana, address(c), 100, 0, hasta, "n", f);
        assertTrue(m.authorizationState(ana, "n"));
        assertEq(m.cargado(ana), 100);
        vm.prank(ana);
        m.burn(1);
    }

    function _acciones() private {
        vm.prank(empresa);
        l.presente(); // acepta que la nombren
        ILiquidador.Accion memory a;
        a.destino = address(l);
        a.datos = abi.encodeCall(l.nombrar, (8, _titular(8), empresa));
        a.sal = "s";
        a.caduca = uint40(block.timestamp + 28 * 3);
        bytes32 id = l.programar(a, _firmas(l.resumenAccion(a), SEIS));
        l.vetarAccion(id, _firmas(_resumenVetoDe(id), TRES));
        a.sal = "t";
        id = l.programar(a, _firmas(l.resumenAccion(a), SEIS));
        vm.warp(block.timestamp + 21);
        fondo.execute(a.destino, a.valor, a.datos, 0, a.sal);
        (address quien,,,) = l.asiento(8);
        assertEq(quien, empresa);
    }

    function _silla() private {
        vm.prank(_titular(0));
        l.presente();
        vm.warp(block.timestamp + 181);
        vm.prank(ana);
        l.aspirar(1);
        (address candidata, uint40 desde) = l.aspirante(1);
        assertEq(candidata, ana);
        assertEq(desde, block.timestamp);
        vm.warp(block.timestamp + 21);
        l.ocupar(1);
        (address quien,,, bool merito) = l.asiento(1);
        assertEq(quien, ana);
        assertTrue(merito);
        (ILiquidador.Cambio[] memory k, uint256 total) = l.cambios(9, 10);
        assertEq(total, 11);
        assertEq(k.length, 2);
        assertEq(k[0].silla, 8);
        assertEq(k[0].quien, empresa);
        assertEq(k[1].silla, 1);
        assertEq(k[1].quien, ana);
        assertEq(k[1].desde, block.timestamp);
        _mayoria();
    }

    /// Ana ha ganado todo lo que hay: ella sola es la mayoría.
    function _mayoria() private {
        vm.warp(m.GENESIS() + 548 * m.DIA());
        ILiquidador.Relevo memory r;
        (r.nuevos[1], r.nuevos[2], r.caduca) = (cualquiera, ana, uint40(block.timestamp + 60 * m.DIA()));
        bytes32 resumen = l.resumenRelevo(r);
        address[] memory cuentas = new address[](1);
        bytes[] memory f = new bytes[](1);
        l.relevar(r, new address[](0), f);
        (cuentas[0], f[0]) = (ana, _firma(ana, resumen));
        l.relevar(r, cuentas, f);
        (uint256 suma, address ultima) = l.apoyos(resumen, address(this));
        assertEq(suma, c.ganado(ana));
        assertEq(ultima, ana);
        assertEq(l.relevos(), 1);
        assertEq(l.semanasPedidas(), 1);
        (address quien,,, bool merito) = l.asiento(2);
        assertEq(quien, ana);
        assertTrue(merito);
    }
}
