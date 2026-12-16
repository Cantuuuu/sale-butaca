# Mapa de la frontera

Butaca vende boletos con butaca numerada para teatro, foros y funciones escolares. Usa las tres pantallas de SALE: el público compra desde el QR del cartel, el equipo vende en taquilla y deja pasar en la puerta, y el dueño arma salas, funciones, descuentos y reportes. Este mapa dice qué funcionó, qué no y qué hizo el módulo en cada caso.

Cada hallazgo se probó contra SALE dev local (`make dev`). Lo que dice "SALE dev" puede no ser igual en producción.

## Lo nuevo del contrato que Butaca aprovecha

| Novedad | Qué hace el módulo | Lo que encontramos |
|---|---|---|
| `AsTeam`: el pase del equipo se verifica con `/sessions` | Taquilla y puerta leen y guardan datos del comercio desde SALE Cobros | Funciona. Es la [petición 1](https://github.com/Cantuuuu/sale-ideas/blob/main/ideas/peticiones-sale.md#equipo), resuelta |
| `member.id` en la sesión `team` | Cada venta y cada entrada quedan a nombre de quien las hizo; el dueño le pone nombre ("Lupita, taquilla") | Es el mismo cada vez que esa persona abre la pantalla. Es texto opaco: no es seguro que sea UUID, y el módulo lo guarda como texto |
| `point` en las sesiones `customer` y `team` | Ventas por QR y un QR ligado a una obra, para que el cartel abra directo sus funciones | Llega antes de pagar. Es la [petición 8](https://github.com/Cantuuuu/sale-ideas/blob/main/ideas/peticiones-sale.md#punto), resuelta |
| Pase de otra pantalla | Los descuentos solo los da la taquilla | SALE dev ahora contesta 409 `wrong_screen` al usar el pase del público como equipo. El hueco F7 de Escanea quedó cerrado en SALE dev |
| `payment.closed_outside` | El efectivo queda como "Efectivo (lo dijo el comercio)", deja entrar y nunca se suma a lo pagado con SALE | Llega solo al módulo que propuso, y después no llega `payment.paid`. Es la [petición 6](https://github.com/Cantuuuu/sale-ideas/blob/main/ideas/peticiones-sale.md#efectivo), resuelta |

## Lo que no se puede, y qué hicimos

| # | Límite | Qué hace el módulo | Qué pedirle a SALE |
|---|---|---|---|
| B1 | El SALE dev fijado no tiene el botón "Cobrado fuera de SALE" | El efectivo solo se probó con eventos firmados en Go: normal, repetido, con la butaca ya tomada, con el pedido ya pagado y con un importe distinto al cotizado | Publicar esa acción en SALE dev para probarlo de punta a punta |
| B2 | Un cobro se puede pagar después de que vence la propuesta: uno se pagó a los 10.25 minutos y SALE lo confirmó | La butaca se aparta 12 minutos. Si el pago llega tarde y la butaca sigue libre, se vuelve a reclamar. Si ya es de otra persona, el pedido queda "Pagó sin butaca" para reubicarlo o devolverle | Que la propuesta vencida no se pueda pagar, o un evento `payment.expired` ([petición 7](https://github.com/Cantuuuu/sale-ideas/blob/main/ideas/peticiones-sale.md#vencidos)) |
| B3 | Después de pagar, SALE quita el marco del módulo | El boleto se queda en el celular (`localStorage` sobrevive al volver a escanear; `sessionStorage` no). Al volver al QR, la persona ve "Tus boletos" con su QR. El folio va en el concepto como respaldo | [Petición 4](https://github.com/Cantuuuu/sale-ideas/blob/main/ideas/peticiones-sale.md#despues) |
| B4 | SALE dev aceptó cobros de $50,000 y de $600,000. `legal.md` dice hasta 6,000 UDIS, "por confirmar" | El módulo pone su propio tope: $50,000 por compra, 10 boletos al público y 50 en taquilla | Confirmar el tope por cobro |
| B5 | SALE no devuelve dinero ni avisa a quien pagó | Al cancelar, el panel lista "Por devolver" con folio, importe, método y QR, incluidos los pagos que llegan después de cancelar. "Ya le devolví" solo lo anota: el dueño devuelve desde su banco o en efectivo. La persona ve "Función cancelada. Pide tu devolución con tu folio …" en "Tus boletos", pero solo si vuelve a escanear | [Peticiones 2 y 5](https://github.com/Cantuuuu/sale-ideas/blob/main/ideas/peticiones-sale.md#avisos) |
| B6 | La puerta tiene que dejar pasar boletos comprados en otro QR, sobre todo en el del cartel. `screens.md` dice que los reportes de todo el comercio van en `merchant` | La puerta enseña solo el boleto o el folio que la persona tiene en la mano y el conteo "Entraron n de m" de la función, sin montos ni listas. Ventas, importes y devoluciones viven en el panel | Decir en `screens.md` si el equipo puede leer datos de otro QR del mismo comercio |
| B7 | `payment.closed_outside` no prueba un pago | El dueño decidió que sí deja entrar. En los reportes va aparte y con su leyenda | Nada: el contrato ya lo dice |
| B8 | La pantalla `team` tiene que avisar `sale:ready`. Si no hay nada que vender y lo avisa, SALE no ofrece otra forma de cobrar | Sin funciones ni cobros por retomar, no avisa `ready` | Nada |
| B9 | SALE da el `member.id` del equipo, pero no su nombre | El dueño le pone nombre en "Tu equipo". El panel usa una llave opaca (`sha256(install_id:member_id)`, 16 caracteres) y nunca enseña el `member.id`. Quien aún no tiene nombre aparece como "Sin nombre" | Un nombre visible opcional en `member`, o decir que no lo habrá |
| B10 | No hay forma de listar los QR del comercio. El módulo solo conoce los que ya se abrieron o con los que ya se pagó | "Tus QR" enseña los QR vistos. Para ligar el cartel a una obra, alguien tiene que escanearlo una vez antes | Un endpoint con los QR del comercio, o un evento cuando se crea uno |
| B11 | Ligar un QR a una obra es solo una vista: con el pase de `customer` se puede proponer cualquier función | El público solo ve las funciones de esa obra, y el servidor sigue validando precios, butacas y cupo de cualquier función a la venta | Nada: no es un control de acceso |
| B12 | La cámara del equipo (`camera.business`) se da sin preguntar, pero el lector lee muchas veces por segundo | Se toma el primer QR de cada lectura. El mismo código no se vuelve a mandar mientras siga enfrente, y uno ya admitido se ignora 5 segundos. Después, la puerta contesta "Ya entró a las HH:MM". Si no hay cámara, queda la entrada a mano | Nada |

## Datos

- **De quien paga:** nada. Ni celular, ni nombre, ni `payer_ref`. El boleto se encuentra con un token aleatorio que vive en su celular (se guarda solo su SHA-256) o con el folio.
- **Del equipo:** el `member.id` de quien vendió o dejó pasar, cuándo abrió la taquilla y el nombre que le pone el dueño. Nunca se enseña el `member.id`.
- **Del comercio:** salas, obras, funciones, precios, descuentos, pedidos, boletos, entradas y los QR vistos.

## Cómo se repite

`make dev` y `make e2e`. Las pruebas en `e2e/` recorren contra SALE dev:
- la compra del público;
- la taquilla con descuento;
- la puerta por QR y por folio;
- el equipo con nombre;
- el QR ligado a una obra;
- la cancelación con su devolución.

El efectivo (B1), el pago tardío después de cancelar y la reubicación se cubren con pruebas Go con eventos firmados. B2 a B4 se probaron a mano contra SALE dev el 15 de diciembre de 2026.
