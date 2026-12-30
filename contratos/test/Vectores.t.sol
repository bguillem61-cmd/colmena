// SPDX-License-Identifier: Apache-2.0
pragma solidity 0.8.39;

import {Caja} from "../src/Caja.sol";
import {Liquidador} from "../src/Liquidador.sol";
import {Moneda} from "../src/Moneda.sol";
import {Arbol, Base} from "./Base.sol";

/// @dev Los contratos y los programas en Go tienen que calcular lo mismo. Los ficheros de spec/vectores se hicieron con
/// otros programas (la biblioteca de árboles de OpenZeppelin y un cálculo EIP-712 aparte), no con estos contratos.
contract VectoresTest is Base {
    string v;

    function setUp() public {
        vm.chainId(42161);
        vm.warp(AHORA);
    }

    // ------------------------------------------------------------ árboles

    function test_arboles_iguales_que_openzeppelin() public {
        v = vm.readFile("../spec/vectores/merkle.json");
        _desplegar(86400, 0);
        uint256 casos;
        for (; vm.keyExistsJson(v, string.concat("$.casos[", vm.toString(casos), "]")); ++casos) {
            _arbol(string.concat("$.casos[", vm.toString(casos), "]"));
        }
        assertEq(casos, 6);
    }

    function _arbol(string memory caso) private {
        uint256 n;
        while (vm.keyExistsJson(v, string.concat(caso, ".hojas[", vm.toString(n), "]"))) ++n;
        bytes32[] memory hojas = new bytes32[](n);
        uint256 pagadas;
        uint256 foto = vm.snapshotState();
        bytes32 raiz = vm.parseJsonBytes32(v, string.concat(caso, ".raiz"));
        _abrir(raiz);
        for (uint256 i; i < n; ++i) {
            string memory h = string.concat(caso, ".hojas[", vm.toString(i), "]");
            address cuenta = vm.parseJsonAddress(v, string.concat(h, "[1]"));
            uint256 nuevas = vm.parseJsonUint(v, string.concat(h, "[2]"));
            uint256 uso = vm.parseJsonUint(v, string.concat(h, "[3]"));
            hojas[i] = Arbol.hoja(7, cuenta, nuevas, uso);
            string memory p = string.concat(caso, ".pruebas['", vm.toLowercase(vm.toString(cuenta)), "']");
            if (!vm.keyExistsJson(v, p)) continue;
            Caja.Cobro[] memory c = new Caja.Cobro[](1);
            c[0] = Caja.Cobro(7, cuenta, nuevas, uso, vm.parseJsonBytes32Array(v, p));
            caja.cobrar(c);
            assertEq(moneda.balanceOf(cuenta), nuevas + uso);
            ++pagadas;
        }
        assertGt(pagadas, 0);
        assertEq(Arbol.construir(hojas)[0], raiz, "el arbol de estas pruebas tambien es el mismo");
        vm.revertToState(foto);
    }

    function _abrir(bytes32 raiz) private {
        deal(address(moneda), address(caja), 1e24);
        vm.prank(address(liq));
        caja.abrirEpoca(7, raiz, 1e24, 0);
    }

    /// Raíces calculadas con el paquete interno/merkle, en Go, para las mismas hojas.
    function test_arboles_iguales_que_en_go() public pure {
        assertEq(_raizDe(1), 0xdcfe520ee91dc4a808ca108888a687baeca0db2564e79f8939c5ddc1161c65bb);
        assertEq(_raizDe(2), 0xeb102f8781847013af7f13183debdb58388b6e82adb7b678dd59d52236d414bd);
        assertEq(_raizDe(7), 0x08379ba6a7bd86c316a38d8661f9e5152b4e17964060957bb4a3792c3dc46b33);
        assertEq(_raizDe(1000), 0x9965703461f3d72e663b5444566d45e9f646c297e52d853e3fa8e1959d7d9889);
    }

    function _raizDe(uint256 n) private pure returns (bytes32) {
        bytes32[] memory h = new bytes32[](n);
        for (uint256 i; i < n; ++i) {
            uint256 azar = uint256(keccak256(abi.encode(i)));
            h[i] = Arbol.hoja(3, address(uint160(azar)), uint96(azar), i % 5);
        }
        return Arbol.construir(h)[0];
    }

    // ------------------------------------------------------------ firmas

    function _texto(string memory donde) private view returns (string memory) {
        return vm.parseJsonString(v, donde);
    }

    function _crearLiquidador() private {
        v = vm.readFile("../spec/vectores/informe.json");
        address donde = vm.parseJsonAddress(v, "$.liquidador");
        assertEq(vm.parseJsonUint(v, "$.cadena_id"), block.chainid);
        deployCodeTo(
            "Liquidador.sol:Liquidador",
            abi.encode("X", "X", empresa, _nueve(), block.timestamp, uint256(1), uint256(0), uint256(0)),
            donde
        );
        _usar(Liquidador(donde));
        claveDe[vm.parseJsonAddress(v, "$.firmante")] = vm.parseJsonUint(v, "$.clave");
    }

    function _caso(string memory lista, uint256 i) private pure returns (string memory) {
        return string.concat("$.", lista, "[", vm.toString(i), "]");
    }

    function _comprobarFirma(string memory p, bytes32 resumen, string memory tipado) private view {
        assertEq(resumen, vm.parseJsonBytes32(v, string.concat(p, ".resumen")), p);
        assertEq(resumen, vm.eip712HashTypedData(tipado), string.concat("calculo aparte de Foundry: ", p));
        bytes memory firma = vm.parseJsonBytes(v, string.concat(p, ".firma"));
        assertEq(firma, _firma(vm.parseJsonAddress(v, "$.firmante"), resumen), p);
    }

    function _tipado(string memory tipo, string memory campos, bool esMoneda, string memory mensaje)
        private
        view
        returns (string memory)
    {
        string memory dominio = string.concat(
            '"domain":{"name":"',
            esMoneda ? _texto("$.nombre_moneda") : "Liquidador",
            '","version":"1","chainId":42161,"verifyingContract":"',
            _texto(esMoneda ? "$.moneda" : "$.liquidador"),
            '"}'
        );
        string memory base = string.concat(
            '{"types":{"EIP712Domain":[{"name":"name","type":"string"},{"name":"version","type":"string"},',
            '{"name":"chainId","type":"uint256"},{"name":"verifyingContract","type":"address"}],"',
            tipo
        );
        return
            string.concat(base, '":[', campos, ']},"primaryType":"', tipo, '",', dominio, ',"message":{', mensaje, "}}");
    }

    function _campo(string memory nombre, string memory tipo) private pure returns (string memory) {
        return string.concat('{"name":"', nombre, '","type":"', tipo, '"}');
    }

    function _valor(string memory p, string memory nombre) private view returns (string memory) {
        return string.concat('"', nombre, '":"', _texto(string.concat(p, ".", nombre)), '"');
    }

    function _vetosA(uint32 e, uint256 intento) private {
        vm.record();
        liq.vetos(e);
        (bytes32[] memory leidos,) = vm.accesses(address(liq));
        vm.store(address(liq), leidos[0], bytes32(intento));
        assertEq(liq.vetos(e), intento);
    }

    function test_informes_y_sus_vetos() public {
        _crearLiquidador();
        for (uint256 i; i < 3; ++i) {
            string memory p = _caso("informes", i);
            Liquidador.Informe memory r = Liquidador.Informe({
                epoca: uint32(vm.parseJsonUint(v, string.concat(p, ".epoca"))),
                u: vm.parseJsonUint(v, string.concat(p, ".u")),
                uso: vm.parseJsonUint(v, string.concat(p, ".uso")),
                raiz: vm.parseJsonBytes32(v, string.concat(p, ".raiz")),
                datos: vm.parseJsonBytes32(v, string.concat(p, ".datos")),
                firme: vm.parseJsonBool(v, string.concat(p, ".firme"))
            });
            uint256 intento = vm.parseJsonUint(v, string.concat(p, ".intento"));
            _vetosA(r.epoca, intento);
            _comprobarFirma(p, liq.resumenInforme(r), _informeTipado(p, r, intento));

            string memory q = _caso("vetos", i);
            bytes32 id = vm.parseJsonBytes32(v, string.concat(q, ".id"));
            assertEq(id, liq.resumenInforme(r));
            _comprobarFirma(q, _resumenVetoDe(id), _tipado("Veto", _campo("id", "bytes32"), false, _valor(q, "id")));
        }
    }

    function _informeTipado(string memory p, Liquidador.Informe memory r, uint256 intento)
        private
        view
        returns (string memory)
    {
        string memory campos = string.concat(
            _campo("epoca", "uint32"),
            ",",
            _campo("u", "uint256"),
            ",",
            _campo("uso", "uint256"),
            ",",
            _campo("raiz", "bytes32"),
            ",",
            _campo("datos", "bytes32")
        );
        campos = string.concat(campos, ",", _campo("firme", "bool"), ",", _campo("intento", "uint32"));
        string memory mensaje = string.concat(
            '"epoca":',
            vm.toString(r.epoca),
            ",",
            _valor(p, "u"),
            ",",
            _valor(p, "uso"),
            ",",
            _valor(p, "raiz"),
            ",",
            _valor(p, "datos")
        );
        mensaje = string.concat(mensaje, ',"firme":', vm.toString(r.firme), ',"intento":', vm.toString(intento));
        return _tipado("Informe", campos, false, mensaje);
    }

    function test_acciones_y_sus_vetos() public {
        _crearLiquidador();
        string memory campos = string.concat(
            _campo("destino", "address"),
            ",",
            _campo("valor", "uint256"),
            ",",
            _campo("datos", "bytes"),
            ",",
            _campo("sal", "bytes32")
        );
        campos = string.concat(campos, ",", _campo("firme", "bool"), ",", _campo("caduca", "uint40"));
        for (uint256 i; i < 3; ++i) {
            string memory p = _caso("acciones", i);
            Liquidador.Accion memory a = Liquidador.Accion({
                destino: vm.parseJsonAddress(v, string.concat(p, ".destino")),
                valor: vm.parseJsonUint(v, string.concat(p, ".valor")),
                datos: vm.parseJsonBytes(v, string.concat(p, ".datos")),
                sal: vm.parseJsonBytes32(v, string.concat(p, ".sal")),
                firme: vm.parseJsonBool(v, string.concat(p, ".firme")),
                caduca: uint40(vm.parseJsonUint(v, string.concat(p, ".caduca")))
            });
            string memory mensaje = string.concat(
                _valor(p, "destino"),
                ",",
                _valor(p, "valor"),
                ",",
                _valor(p, "datos"),
                ",",
                _valor(p, "sal"),
                ',"firme":',
                vm.toString(a.firme),
                ',"caduca":',
                vm.toString(a.caduca)
            );
            _comprobarFirma(p, liq.resumenAccion(a), _tipado("Accion", campos, false, mensaje));
            bytes32 id = vm.parseJsonBytes32(v, string.concat(p, ".id"));
            assertEq(id, fondo.hashOperation(a.destino, a.valor, a.datos, 0, a.sal));

            string memory q = _caso("vetos_accion", i);
            assertEq(vm.parseJsonBytes32(v, string.concat(q, ".id")), id);
            _comprobarFirma(q, _resumenVetoDe(id), _tipado("Veto", _campo("id", "bytes32"), false, _valor(q, "id")));
        }
        // El segundo caso es, de verdad, una llamada a nombrar.
        assertEq(
            vm.parseJsonBytes(v, "$.acciones[1].datos"),
            abi.encodeCall(
                liq.nombrar, (8, 0x4444444444444444444444444444444444444444, 0x5555555555555555555555555555555555555555)
            )
        );
    }

    function test_relevos() public {
        _crearLiquidador();
        string memory campos = string.concat(
            _campo("nuevos", "address[9]"), ",", _campo("caduca", "uint40"), ",", _campo("numero", "uint32")
        );
        for (uint256 i; i < 3; ++i) {
            string memory p = _caso("relevos", i);
            Liquidador.Relevo memory r;
            address[] memory nuevos = vm.parseJsonAddressArray(v, string.concat(p, ".nuevos"));
            assertEq(nuevos.length, 9);
            string memory lista;
            for (uint256 k; k < 9; ++k) {
                r.nuevos[k] = nuevos[k];
                lista = string.concat(lista, k == 0 ? '"' : ',"', vm.toString(nuevos[k]), '"');
            }
            r.caduca = uint40(vm.parseJsonUint(v, string.concat(p, ".caduca")));
            uint256 numero = vm.parseJsonUint(v, string.concat(p, ".numero"));
            vm.store(address(liq), bytes32(uint256(10)), bytes32(numero << 112)); // como si ya hubiera habido otros
            assertEq(liq.relevos(), numero);
            string memory mensaje = string.concat(
                '"nuevos":[', lista, '],"caduca":', vm.toString(r.caduca), ',"numero":', vm.toString(numero)
            );
            _comprobarFirma(p, liq.resumenRelevo(r), _tipado("Relevo", campos, false, mensaje));
        }
    }

    /// La prueba buena: la Moneda acepta las firmas guardadas y mueve las monedas.
    function test_envios_con_firma() public {
        _crearLiquidador();
        address donde = vm.parseJsonAddress(v, "$.moneda");
        deployCodeTo(
            "Moneda.sol:Moneda",
            abi.encode(
                _texto("$.nombre_moneda"),
                "E",
                address(liq),
                address(caja),
                address(boveda),
                address(fondo),
                block.timestamp,
                uint256(1),
                uint256(0),
                uint256(0)
            ),
            donde
        );
        moneda = Moneda(donde);
        deal(donde, vm.parseJsonAddress(v, "$.firmante"), 10e18);
        string memory campos = string.concat(
            _campo("from", "address"),
            ",",
            _campo("to", "address"),
            ",",
            _campo("value", "uint256"),
            ",",
            _campo("validAfter", "uint256")
        );
        campos = string.concat(campos, ",", _campo("validBefore", "uint256"), ",", _campo("nonce", "bytes32"));
        for (uint256 i; i < 2; ++i) {
            _envio(_caso("envios", i), campos);
        }
    }

    function _envio(string memory p, string memory campos) private {
        address de = vm.parseJsonAddress(v, string.concat(p, ".from"));
        address a = vm.parseJsonAddress(v, string.concat(p, ".to"));
        uint256 valor = vm.parseJsonUint(v, string.concat(p, ".value"));
        uint256 desde = vm.parseJsonUint(v, string.concat(p, ".validAfter"));
        uint256 hasta = vm.parseJsonUint(v, string.concat(p, ".validBefore"));
        bytes32 numero = vm.parseJsonBytes32(v, string.concat(p, ".nonce"));
        string memory mensaje = string.concat(
            _valor(p, "from"),
            ",",
            _valor(p, "to"),
            ",",
            _valor(p, "value"),
            ",",
            _valor(p, "validAfter"),
            ",",
            _valor(p, "validBefore")
        );
        mensaje = string.concat(mensaje, ",", _valor(p, "nonce"));
        _comprobarFirma(
            p,
            _resumenTransferencia(moneda, de, a, valor, desde, hasta, numero),
            _tipado("TransferWithAuthorization", campos, true, mensaje)
        );
        bytes memory firma = vm.parseJsonBytes(v, string.concat(p, ".firma"));
        moneda.transferWithAuthorization(de, a, valor, desde, hasta, numero, firma);
        assertEq(moneda.balanceOf(a), valor);
    }

    /// El número de función es el que ya usan otras monedas con este tipo de envío.
    function test_numero_de_la_funcion_de_envio() public pure {
        assertEq(Moneda.transferWithAuthorization.selector, bytes4(0xcf092995));
    }
}
