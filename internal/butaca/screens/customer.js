import { attempt, call, pesos, ready } from "./ui/sale.js";

const find = (selector) => document.querySelector(selector);
const installID = new URLSearchParams(location.search).get("install_id");
const storageKey = `butaca:${installID}`;
const selectedSeats = new Set();
let timeZone = "America/Mexico_City";
let currentPerformance;
let currentMap;
let readySent = false;

function notifyReady() {
  if (readySent) return;
  readySent = true;
  ready();
}

function storedTokens() {
  try {
    const tokens = JSON.parse(localStorage.getItem(storageKey) ?? "[]");
    return Array.isArray(tokens) ? tokens.filter((token) => typeof token === "string") : [];
  } catch {
    return [];
  }
}

function saveToken(token) {
  const tokens = storedTokens();
  tokens.push(token);
  try {
    localStorage.setItem(storageKey, JSON.stringify(tokens.slice(-20)));
  } catch {
    throw new Error("No pudimos guardar tus boletos en este celular.");
  }
}

function dateAndTime(value) {
  return new Intl.DateTimeFormat("es-MX", {
    dateStyle: "medium",
    timeStyle: "short",
    timeZone,
  }).format(new Date(value));
}

function add(parent, tag, text, className) {
  const child = document.createElement(tag);
  if (text) child.textContent = text;
  if (className) child.className = className;
  parent.append(child);
  return child;
}

async function loadOrders() {
  const tokens = storedTokens();
  if (tokens.length === 0) return [];
  const result = await call("POST", "api/my-orders", { tokens });
  return result.orders ?? [];
}

function renderOrders(orders) {
  const section = find("#my-orders");
  const list = find("#orders-list");
  list.replaceChildren();
  section.hidden = orders.length === 0;
  for (const order of orders) {
    const card = add(list, "article", null, "order-card");
    add(card, "h2", order.show_title);
    add(card, "p", `${order.hall_name} · ${dateAndTime(order.starts_at)}`, "muted");
    add(card, "p", `Folio ${order.folio}`);
    if (order.refunded) {
      add(card, "p", `El organizador ya registró tu devolución del folio ${order.folio}.`);
      continue;
    }
    if (order.refund_requested) {
      add(
        card,
        "p",
        `Esta compra se va a devolver. Pide tu devolución con tu folio ${order.folio}.`,
      );
      continue;
    }
    if (order.performance_status === "cancelled") {
      add(
        card,
        "p",
        order.status === "paid" || order.status === "outside"
          ? `Función cancelada. Pide tu devolución con tu folio ${order.folio}.`
          : "Función cancelada.",
      );
      continue;
    }
    if (order.status === "held") {
      add(card, "p", "Tu compra sigue pendiente. Vuelve a escanear el QR para actualizar.");
      continue;
    }
    const ticketList = add(card, "div", null, "ticket-list");
    for (const ticket of order.tickets ?? []) {
      const ticketCard = add(ticketList, "article", null, "ticket-card");
      ticketCard.dataset.code = ticket.code;
      add(ticketCard, "h3", ticket.has_seat ? `Butaca ${ticket.label}` : "Pagó sin butaca");
      add(
        ticketCard,
        "p",
        `Zona ${ticket.zone}: ${ticket.zone_name} · ${pesos(ticket.price_cents)}`,
      );
      if (ticket.discount_percent > 0) {
        add(ticketCard, "p", `Descuento ${ticket.discount_name} · ${ticket.discount_percent}%`);
      }
      const svg = new ZXing.BrowserQRCodeSvgWriter().write(ticket.code, 180, 180);
      svg.setAttribute("role", "img");
      svg.setAttribute("aria-label", `QR de boleto ${ticket.has_seat ? ticket.label : ""}`.trim());
      ticketCard.append(svg);
    }
  }
}

function renderPerformances(performances, linkedShow) {
  const list = find("#performances");
  list.replaceChildren();
  if (performances.length === 0) {
    add(
      list,
      "p",
      linkedShow ? "Esta obra no tiene funciones a la venta." : "Aún no hay funciones a la venta.",
      "muted",
    );
    return;
  }
  for (const performance of performances) {
    const card = add(list, "article", null, "function-card");
    add(card, "h2", performance.show_title);
    add(card, "p", `${performance.hall_name} · ${dateAndTime(performance.starts_at)}`, "muted");
    add(card, "p", `${performance.available} lugares disponibles`);
    const prices = (performance.prices ?? []).map(
      (price) => `${price.zone_name}: ${pesos(price.amount_cents)}`,
    );
    add(card, "p", prices.join(" · "));
    const choose = add(card, "button", "Elegir boletos", "secondary");
    choose.type = "button";
    choose.addEventListener("click", () => attempt(() => selectPerformance(performance)));
  }
}

function renderLegend(rows) {
  const legend = find("#zone-legend");
  legend.replaceChildren();
  const zones = new Map();
  for (const row of rows ?? []) {
    for (const cell of row.cells) {
      if (!cell.aisle && cell.zone) zones.set(cell.zone, cell.zone_name);
    }
  }
  for (const [number, name] of zones) add(legend, "span", `${number}: ${name}`, "muted");
}

function renderMap(map) {
  currentMap = map;
  selectedSeats.clear();
  find("#performance-title").textContent = map.show_title;
  find("#performance-meta").textContent = `${map.hall_name} · ${dateAndTime(map.starts_at)}`;
  const seatMap = find("#seat-map");
  seatMap.replaceChildren();
  find("#zone-legend").hidden = map.hall_type === "general";
  find("#quantity-label").hidden = map.hall_type !== "general";
  if (map.hall_type === "general") {
    const quantity = find("#quantity");
    quantity.max = String(Math.min(10, map.available));
    quantity.value = map.available > 0 ? "1" : "0";
    find("#quantity-label").firstChild.textContent = `Cuántos boletos (quedan ${map.available})`;
  } else {
    renderLegend(map.rows);
    for (const row of map.rows) {
      const rowElement = add(seatMap, "div", null, "map-row");
      add(rowElement, "span", row.label, "row-label");
      for (const cell of row.cells) {
        if (cell.aisle) {
          add(rowElement, "span", "", "aisle");
          continue;
        }
        const button = add(rowElement, "button", cell.label, "seat");
        button.type = "button";
        button.disabled = !cell.available;
        button.dataset.seatId = cell.seat_id;
        button.dataset.price = String(cell.amount_cents);
        button.setAttribute("aria-pressed", "false");
        button.setAttribute(
          "aria-label",
          `Fila ${row.label}, butaca ${cell.label}, zona ${cell.zone_name}, ${pesos(cell.amount_cents)}${cell.available ? "" : ", ocupada"}`,
        );
        button.addEventListener("click", () => toggleSeat(button));
      }
    }
  }
  find("#performance-list").hidden = true;
  find("#seat-selection").hidden = false;
  updateSummary();
}

function toggleSeat(button) {
  const id = button.dataset.seatId;
  if (selectedSeats.has(id)) {
    selectedSeats.delete(id);
    button.setAttribute("aria-pressed", "false");
  } else if (selectedSeats.size < 10) {
    selectedSeats.add(id);
    button.setAttribute("aria-pressed", "true");
  } else {
    find("#problem").textContent = "Puedes elegir hasta 10 boletos.";
    find("#problem").hidden = false;
  }
  updateSummary();
}

function updateSummary() {
  if (!currentMap) return;
  const isGeneral = currentMap.hall_type === "general";
  const count = isGeneral ? Number(find("#quantity").value) : selectedSeats.size;
  const total = isGeneral
    ? count * currentMap.price
    : Array.from(selectedSeats).reduce((sum, id) => {
        const seat = find(`[data-seat-id="${CSS.escape(id)}"]`);
        return sum + Number(seat?.dataset.price ?? 0);
      }, 0);
  find("#selection-summary").textContent = isGeneral
    ? `${count} de hasta ${Math.min(10, currentMap.available)} boletos`
    : `${count} de hasta 10 butacas`;
  find("#estimated-total").textContent = total > 0 ? `Total: ${pesos(total)}` : "";
  find("#purchase-button").disabled = count < 1 || count > 10 || count > currentMap.available;
  find("#purchase-button").textContent = total > 0 ? `Seguir con ${pesos(total)}` : "Seguir";
}

async function selectPerformance(performance) {
  currentPerformance = performance;
  const map = await call(
    "GET",
    `api/public/performances/${performance.id}?install_id=${encodeURIComponent(installID)}`,
  );
  renderMap(map);
}

async function refreshMap() {
  if (!currentPerformance) return;
  const map = await call(
    "GET",
    `api/public/performances/${currentPerformance.id}?install_id=${encodeURIComponent(installID)}`,
  );
  renderMap(map);
}

async function load() {
  find("#retry").hidden = false;
  const session = await call("GET", "api/customer/session");
  timeZone = session.time_zone;
  const linkedShowID = session.show_id ?? null;
  const [catalogue, orders] = await Promise.all([
    call("GET", `api/public/performances?install_id=${encodeURIComponent(installID)}`),
    loadOrders(),
  ]);
  const allPerformances = catalogue.performances ?? [];
  const performances = linkedShowID
    ? allPerformances.filter((performance) => performance.show_id === linkedShowID)
    : allPerformances;
  renderOrders(orders);
  renderPerformances(performances, linkedShowID !== null);
  const hasOffers = performances.length > 0 || orders.length > 0;
  find("#retry").hidden = hasOffers;
  if (linkedShowID ? performances.length > 0 : hasOffers) notifyReady();
}

find("#back-to-list").addEventListener("click", () => {
  currentPerformance = undefined;
  currentMap = undefined;
  find("#seat-selection").hidden = true;
  find("#performance-list").hidden = false;
  find("#problem").hidden = true;
});

find("#quantity").addEventListener("input", updateSummary);

find("#purchase-form").addEventListener("submit", (event) => {
  event.preventDefault();
  attempt(async () => {
    const order = { performance_id: currentPerformance.id };
    if (currentMap.hall_type === "general") {
      order.quantity = Number(find("#quantity").value);
    } else {
      order.seat_ids = Array.from(selectedSeats);
    }
    let reply;
    try {
      reply = await call("POST", "api/orders", order);
    } catch (error) {
      if (error.status === 409) await refreshMap();
      throw error;
    }
    saveToken(reply.order_token);
    parent.postMessage(
      { type: "sale:proposal", proposalId: reply.proposal_id },
      document.body.dataset.saleOrigin,
    );
  });
});

async function loadWithFeedback() {
  let failed = false;
  await attempt(async () => {
    try {
      await load();
    } catch (error) {
      failed = true;
      throw error;
    }
  });
  if (failed) notifyReady();
}

find("#retry").addEventListener("click", loadWithFeedback);

loadWithFeedback();
