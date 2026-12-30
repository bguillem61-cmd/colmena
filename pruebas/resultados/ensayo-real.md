# Prueba cerrada en Arbitrum One

De 2026-12-30T10:35:04Z a 2026-12-30T10:57:40Z. 22 de 22 pruebas bien. Ha costado 0,000413 ETH.

La moneda se llama «PRUEBA CERRADA SIN VALOR» y no sirve para nada. Lleva los mismos contratos que la definitiva, con un reloj en el que un día dura 12 segundos.

**No es de verdad:** la IA es de mentira; los servidores y los voluntarios son procesos de un mismo ordenador.

**Lo que pasó por el camino.** Se paró una vez a mitad, a las 10:47 UTC: una recarga recién firmada se rechazó porque el servidor leía la cadena en un acceso que iba un segundo por detrás. Se corrigió el programa (a97fc57) y se siguió con la misma moneda, apagando y encendiendo los tres servidores. Hubo un intento anterior, el mismo día a las 09:50, con 19 de 21: las dos que fallaron eran del segundo programa de cuentas, que pedía a la cadena más datos de los que dan los accesos públicos.

## Qué se ha comprobado

- Bien: cada servidor tiene para sus comisiones.
- Bien: cualquiera puede leer el código de los contratos en un archivo público.
- Bien: red comprobar rehace la semana 0 y da lo mismo que la cadena.
- Bien: el segundo programa rehace la semana 0 y da lo mismo.
- Bien: con la moneda cerrada no se puede enviar.
- Bien: los contratos existen, están enlazados y la moneda nace cerrada.
- Bien: de cada 100 monedas creadas, 85 para quien trabaja, 10 para la empresa y 5 para el fondo.
- Bien: ninguna moneda llegó antes de 40 DIA.
- Bien: quien ayuda cobra sin hacer nada ni tener ETH.
- Bien: lo de la empresa está bloqueado un año.
- Bien: recargar 5 monedas para usar la IA, sin tener ETH.
- Bien: una pregunta pagada gasta justo lo que ocupa la respuesta.
- Bien: la empresa adelanta la apertura con 7 DIA de aviso.
- Bien: un momento antes de la fecha sigue sin poderse enviar.
- Bien: abierta, una persona envía monedas a otra.
- Bien: con un servidor entero apagado se sigue pagando.
- Bien: el servidor vuelve solo al encenderlo.
- Bien: lo gastado se destruye: entero si esa semana acabó con la moneda cerrada, el 30 % si acabó abierta.
- Bien: los pagos de esa semana suman justo lo que apartó la Caja.
- Bien: quien inventa sus respuestas no cobra nada.
- Bien: red comprobar rehace la semana 9 y da lo mismo que la cadena.
- Bien: el segundo programa rehace la semana 9 y da lo mismo.

## Contratos

- liquidador: [`0xfce05e69…`](https://arbiscan.io/address/0xfce05e696e2ab1ee27b5f7a8ab6cd17fd21230f0)
- moneda: [`0x6de8bfba…`](https://arbiscan.io/address/0x6de8bfba44543bb8d7c0efcd6e37ca1fec9f8ba3)
- caja: [`0xcd54ed24…`](https://arbiscan.io/address/0xcd54ed2437cf1f4c871ec3931904b1a00517407a)
- boveda: [`0x7559a959…`](https://arbiscan.io/address/0x7559a95966d8fb0e6e8ba268524049b3ab191bae)
- fondo: [`0x00e80915…`](https://arbiscan.io/address/0x00e809153e4424d057f51845c78f6e6bc9d668b6)
- registro: [`0x48d479e6…`](https://arbiscan.io/address/0x48d479e60eacb22df5091a50431bcdbc29c39a9c)

## Transacciones (34)

- [`0xd13dbd27…`](https://arbiscan.io/tx/0xd13dbd275b67b3c226b21b23e72cc3e67f13d3fdd632cddd978e004dd8ec3bb1): fondo.RoleGranted, fondo.MinDelayChange, fondo.RoleRevoked
- [`0xea64beb0…`](https://arbiscan.io/tx/0xea64beb048ea0fb8acd32875f9261061129c600406aa35d1b46404932423f49d): liquidador.Publicado
- [`0xea13ea20…`](https://arbiscan.io/tx/0xea13ea204f8372aec5afbc8f66912da00506cb372b7cf08291f0ba712e057992): liquidador.Finalizado, moneda.Transfer, moneda.Acunado, caja.EpocaAbierta
- [`0x5b7df740…`](https://arbiscan.io/tx/0x5b7df74084bf0c4cb499102df2c6fbe8721f101a0cef57184af1e31282e7411a): caja.Cobrado, moneda.Transfer
- [`0x0c2cec81…`](https://arbiscan.io/tx/0x0c2cec811e38d8f754835bfe7f9f20637ac9758063e6cb8508a9180d14486243): liquidador.Publicado
- [`0xc23d47d3…`](https://arbiscan.io/tx/0xc23d47d3fc108702028868444e32d8491b4df290babd1f596568b3e7f07aa32c): liquidador.Finalizado, moneda.Transfer, moneda.Acunado, caja.EpocaAbierta
- [`0x6c1b6761…`](https://arbiscan.io/tx/0x6c1b676124f7cdb39b0f27477d02e65645860c6977a3ddca0dd68561fb934a80): caja.Cobrado, moneda.Transfer
- [`0x99c3fea5…`](https://arbiscan.io/tx/0x99c3fea535c2cef564154a7875ceca35ae17e05c43e2c8b9c945bfe3a62c481d): liquidador.Publicado
- [`0x47b8bf91…`](https://arbiscan.io/tx/0x47b8bf9187c521312475f81bc4cbbdf1823654323fe8e64f35d34b32228b5c28): moneda.AuthorizationUsed, moneda.Transfer
- [`0x443dcda4…`](https://arbiscan.io/tx/0x443dcda408620a56ee70d1dac3bcb635bee8bdf57b20f3cd175a778f739b4813): moneda.AperturaAnunciada
- [`0x7208c4cc…`](https://arbiscan.io/tx/0x7208c4cc62699d2ea5acbb773dfab18722dda5a461bec3bd55f382877e121f85): liquidador.Finalizado, moneda.Transfer, moneda.Acunado, caja.EpocaAbierta
- [`0xf9c1e0a5…`](https://arbiscan.io/tx/0xf9c1e0a59a4fd5f047ce5f1724c0dc2c1798a93d67eba71c933a455aa46b049c): caja.Cobrado, moneda.Transfer
- [`0x46feebab…`](https://arbiscan.io/tx/0x46feebabe47edb708e757782489b5b7bd810e3f69afa5f1d9b5cae0b3f78f006): liquidador.Publicado
- [`0x1c238768…`](https://arbiscan.io/tx/0x1c238768caf0cf89c3789a73a9cdb893dec8fa611f9118ae834225f9d4a0791c): liquidador.Finalizado, moneda.Transfer, moneda.Acunado, caja.EpocaAbierta
- [`0xcde6f5fe…`](https://arbiscan.io/tx/0xcde6f5fe805ce7f34b56a0211f5a1979d64fb94a43dfb3c0266cbbd3c345e185): caja.Cobrado, moneda.Transfer
- [`0x1be161b9…`](https://arbiscan.io/tx/0x1be161b9bfbd699f0cff8bb5626057e567b074f886867dc679908c923a06c632): moneda.AuthorizationUsed, moneda.Transfer
- [`0x17d2176a…`](https://arbiscan.io/tx/0x17d2176ad188344c5325fcc75550e88a7e50f6d19832d3c84046abcf39add5e6): liquidador.Publicado
- [`0x85484aa4…`](https://arbiscan.io/tx/0x85484aa474f7d85dd0fba18ca862af83d6225eb510ddcfdde4471e1972c01597): liquidador.Finalizado, moneda.Transfer, moneda.Acunado, caja.EpocaAbierta
- [`0x803ddc64…`](https://arbiscan.io/tx/0x803ddc64c7022be0acbd787406317a600e455b5ae22cd542fd4adab8f7ba67fd): caja.Cobrado, moneda.Transfer
- [`0x7f7f57e7…`](https://arbiscan.io/tx/0x7f7f57e702f17bfaf4ff38ff64127a97b6d7a8abb3fd9273d1315878b7eae798): liquidador.Publicado
- [`0x61071d20…`](https://arbiscan.io/tx/0x61071d2081e9fb38b577eb5c8eab9b70a36d0396c002b703117c9775a7f567a8): liquidador.Finalizado, moneda.Transfer, moneda.Acunado, caja.EpocaAbierta
- [`0x254c2abd…`](https://arbiscan.io/tx/0x254c2abd7c2dbc640ba16865102c1da00969922b2c2d91d1ba664037b8b90249): caja.Cobrado, moneda.Transfer
- [`0x9ab76186…`](https://arbiscan.io/tx/0x9ab7618655a5d8c13914290f51b84dc8f5792a36eac82be0b67b4673a8a3076f): liquidador.Publicado
- [`0x9dda3243…`](https://arbiscan.io/tx/0x9dda32437c1bc9f19d9513d6236c85f266d446324bc67e8e65fee9a6ebf9973c): liquidador.Finalizado, moneda.Transfer, moneda.Acunado, caja.EpocaAbierta
- [`0xacb9b538…`](https://arbiscan.io/tx/0xacb9b538b007ad07da1580cda4d45d00ceb1b25de2757349a9f04fab45479ffe): liquidador.Publicado
- [`0x939319b1…`](https://arbiscan.io/tx/0x939319b1c2c8ede1fe29ed90888f5251ce860f1ee46adac7e3a62e9a84f7b15c): caja.Cobrado, moneda.Transfer
- [`0x330b9412…`](https://arbiscan.io/tx/0x330b941216c201a082a39ef336295750ab8b3c28a02effbe3c31dd71b3927672): liquidador.Finalizado, moneda.Transfer, moneda.Acunado, caja.EpocaAbierta
- [`0xa59882fc…`](https://arbiscan.io/tx/0xa59882fcae6a2cd11106b5f0f9c8edcfb4aad9027e32746bcdfa5e41465b64b2): caja.Cobrado, moneda.Transfer
- [`0x3e9938aa…`](https://arbiscan.io/tx/0x3e9938aa53b3ee449f5c2bf5a60c5c09d889ac57fa2d040efed496430f415a87): liquidador.Publicado
- [`0x931557d4…`](https://arbiscan.io/tx/0x931557d443ba73b362bcd4337376b31b11a4fe29f4ea1881c754aebf77a58021): liquidador.Finalizado, moneda.Transfer, moneda.Acunado, caja.EpocaAbierta
- [`0xdb824fa9…`](https://arbiscan.io/tx/0xdb824fa945375fea43404f4f7052609175329202f88e77bf06c48f432dbbb2a4): caja.Cobrado, moneda.Transfer
- [`0x0c6fc496…`](https://arbiscan.io/tx/0x0c6fc49620838994c93306cc3521475fcf466bcb0762c106a8e673181d5561ad): liquidador.Publicado
- [`0x8009ac80…`](https://arbiscan.io/tx/0x8009ac80aa331bf6fa4914c58385728a4b4d85fe64201dcce50a709dcfbfd325): liquidador.Finalizado, moneda.Transfer, moneda.Acunado, caja.EpocaAbierta
- [`0xc4e19bb9…`](https://arbiscan.io/tx/0xc4e19bb9162717e3be762804ec6198202a8acd74b19902bc051830477f34f2fa): caja.Cobrado, moneda.Transfer
