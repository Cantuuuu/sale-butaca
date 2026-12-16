import { attempt, call, pesos, ready } from "./ui/sale.js";

const find = (selector) => document.querySelector(selector);
const selectedSeats = new Map();
let timeZone = "America/Mexico_City";
let pointName = "";
let currentPerformance;
let currentMap;
let renderedPerformanceID;
let discounts = [];
let currentQuote;
let currentProposalID;
let salesRequestID = 0;

function add(parent, tag, text, className) {
  const child = document.createElement(tag);
  if (text) child.textContent = text;
  if (className) child.className = className;
  parent.append(child);
  return child;
}

function dateAndTime(value) {
  return new Intl.DateTimeFormat("es-MX", {
    dateStyle: "medium",
    timeStyle: "short",
    timeZone,
  }).format(new Date(value));
}

function discountOptions(select, selected = "") {
  select.replaceChildren();
  add(select, "option", "Sin descuento").value = "";
  for (const discount of discounts) {
    const option = add(select, "option", `${discount.name} · ${discount.percent}%`);
    option.value = discount.id;
    option.selected = discount.id === selected;
  }
}

function renderPerformances(performances) {
  const list = find("#performance-list");
  list.replaceChildren();
  if (performances.length === 0) return;
  for (const performance of performances) {
    const card = add(list, "article", null, "function-card");
    add(card, "h2", performance.show_title);
    add(card, "p", `${performance.hall_name} · ${dateAndTime(performance.starts_at)}`, "muted");
    add(card, "p", `${performance.available} lugares disponibles`);
    add(
      card,
      "p",
      (performance.prices ?? [])
        .map((price) => `${price.zone_name}: ${pesos(price.amount_cents)}`)
        .join(" · "),
    );
    const choose = add(card, "button", "Vender boletos", "primary");
    choose.type = "button";
    choose.addEventListener("click", () => attempt(() => selectPerformance(performance)));
  }
}

function renderDiscounts() {
  const names = discounts.map((discount) => `${discount.name} ${discount.percent}%`);
  find("#active-discounts").textContent =
    names.length > 0 ? `Descuentos activos: ${names.join(" · ")}` : "No hay descuentos activos.";
  const generalDiscount = find("#general-discount").value;
  discountOptions(find("#general-discount"), generalDiscount);
}

async function refreshDiscounts() {
  const result = await call("GET", "api/team/discounts");
  discounts = result.discounts ?? [];
  const activeDiscounts = new Set(discounts.map((discount) => discount.id));
  let removedSelection = false;
  const generalDiscount = find("#general-discount").value;
  if (generalDiscount && !activeDiscounts.has(generalDiscount)) removedSelection = true;
  for (const [seatID, discountID] of selectedSeats) {
    if (discountID && !activeDiscounts.has(discountID)) {
      selectedSeats.set(seatID, "");
      removedSelection = true;
    }
  }
  currentQuote = undefined;
  find("#quote-preview").hidden = true;
  renderDiscounts();
  renderSelectedSeats();
  if (!removedSelection) await refreshMap();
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
  if (renderedPerformanceID !== currentPerformance?.id) {
    find("#general-discount").value = "";
    renderedPerformanceID = currentPerformance?.id;
  }
  currentMap = map;
  currentQuote = undefined;
  selectedSeats.clear();
  find("#performance-title").textContent = map.show_title;
  find("#performance-meta").textContent =
    `${map.hall_name} · ${dateAndTime(map.starts_at)} · ${pointName}`;
  find("#available-count").textContent = `${map.available} lugares disponibles`;
  find("#quote-preview").hidden = true;
  find("#quote-button").disabled = map.available < 1;
  const seatMap = find("#seat-map");
  seatMap.replaceChildren();
  const isGeneral = map.hall_type === "general";
  find("#zone-legend").hidden = isGeneral;
  find("#quantity-label").hidden = !isGeneral;
  find("#general-discount-label").hidden = !isGeneral;
  find("#selected-seats").hidden = isGeneral;
  if (isGeneral) {
    const quantity = find("#quantity");
    quantity.max = String(Math.min(50, map.available));
    quantity.value = map.available > 0 ? "1" : "0";
    find("#available-count").textContent = `Cupo general · ${map.available} disponibles`;
    return;
  }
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
      button.setAttribute("aria-pressed", "false");
      button.setAttribute(
        "aria-label",
        `Fila ${row.label}, butaca ${cell.label}, zona ${cell.zone_name}, ${pesos(cell.amount_cents)}${cell.available ? "" : ", ocupada"}`,
      );
      button.addEventListener("click", () => toggleSeat(button));
    }
  }
  renderSelectedSeats();
}

function renderSelectedSeats() {
  const list = find("#selected-list");
  list.replaceChildren();
  for (const [seatID, discountID] of selectedSeats) {
    const button = find(`[data-seat-id="${CSS.escape(seatID)}"]`);
    const label = add(list, "label", `Butaca ${button?.textContent ?? ""}`);
    const select = add(label, "select");
    discountOptions(select, discountID);
    select.addEventListener("change", () => {
      selectedSeats.set(seatID, select.value);
      currentQuote = undefined;
      find("#quote-preview").hidden = true;
    });
  }
  find("#selected-seats").hidden = selectedSeats.size === 0;
  const quantity = Number(find("#quantity").value);
  find("#quote-button").disabled =
    currentMap?.available < 1 ||
    (currentMap?.hall_type === "general"
      ? !Number.isInteger(quantity) ||
        quantity < 1 ||
        quantity > 50 ||
        quantity > currentMap.available
      : selectedSeats.size === 0);
}

function toggleSeat(button) {
  const seatID = button.dataset.seatId;
  if (selectedSeats.has(seatID)) {
    selectedSeats.delete(seatID);
    button.setAttribute("aria-pressed", "false");
  } else if (selectedSeats.size < 50) {
    selectedSeats.set(seatID, "");
    button.setAttribute("aria-pressed", "true");
  } else {
    find("#problem").textContent = "Puedes elegir hasta 50 boletos.";
    find("#problem").hidden = false;
  }
  currentQuote = undefined;
  find("#quote-preview").hidden = true;
  renderSelectedSeats();
}

function requestBody() {
  if (currentMap.hall_type === "general") {
    return {
      performance_id: currentPerformance.id,
      quantity: Number(find("#quantity").value),
      discount_id: find("#general-discount").value || undefined,
    };
  }
  return {
    performance_id: currentPerformance.id,
    seats: [...selectedSeats].map(([seat_id, discount_id]) => ({
      seat_id,
      discount_id: discount_id || undefined,
    })),
  };
}

function renderQuote(quote) {
  currentQuote = quote;
  const list = find("#quote-items");
  list.replaceChildren();
  for (const ticket of quote.tickets ?? []) {
    const discount =
      ticket.discount_percent > 0 ? ` · ${ticket.discount_name} ${ticket.discount_percent}%` : "";
    add(list, "p", `${ticket.label} · ${pesos(ticket.price_cents)}${discount}`);
  }
  find("#quote-total").textContent = `Total: ${pesos(quote.total_cents)}`;
  find("#quote-preview").hidden = false;
}

function continueToPayment(proposalID) {
  if (!proposalID) return;
  parent.postMessage(
    { type: "sale:proposal", proposalId: proposalID },
    document.body.dataset.saleOrigin,
  );
}

async function selectPerformance(performance) {
  currentPerformance = performance;
  const map = await call("GET", `api/team/performances/${performance.id}`);
  renderMap(map);
  currentProposalID = undefined;
  find("#performances").hidden = true;
  find("#sale-section").hidden = false;
  find("#sales-section").hidden = false;
  refreshSalesInBackground();
}

async function refreshMap() {
  if (!currentPerformance) return;
  const map = await call("GET", `api/team/performances/${currentPerformance.id}`);
  renderMap(map);
}

async function loadSales() {
  const requestID = ++salesRequestID;
  const list = find("#today-sales");
  const more = find("#sales-more");
  more.hidden = true;
  list.replaceChildren();
  add(list, "p", "Cargando ventas…", "muted");
  let result;
  try {
    result = await call("GET", "api/team/sales");
  } catch (error) {
    if (requestID !== salesRequestID) return;
    list.replaceChildren();
    add(list, "p", "No pudimos cargar las ventas.", "muted");
    throw error;
  }
  if (requestID !== salesRequestID) return;
  list.replaceChildren();
  more.hidden = !result.more;
  if ((result.sales ?? []).length === 0) {
    add(list, "p", "Aún no hay ventas en este QR.", "muted");
    return result;
  }
  for (const sale of result.sales) {
    const card = add(list, "article", null, "team-sale-card");
    const status = {
      held: "Esperando pago",
      paid: "Pagado con SALE",
      outside: "Efectivo",
    }[sale.status];
    add(card, "h3", `Folio ${sale.folio}`);
    add(card, "p", sale.show_title);
    add(
      card,
      "p",
      `${dateAndTime(sale.created_at)} · ${sale.ticket_count} boletos · ${pesos(sale.total_cents)} · ${status}`,
    );
    if (sale.status === "held" && sale.proposal_id && sale.proposal_id !== currentProposalID) {
      add(card, "p", "Dile este folio a tu cliente: con él entra.");
      const continueButton = add(card, "button", "Continuar al cobro", "primary");
      continueButton.type = "button";
      continueButton.addEventListener("click", () => continueToPayment(sale.proposal_id));
    }
  }
  return result;
}

function refreshSalesInBackground() {
  void loadSales().catch((error) => {
    const problem = find("#problem");
    problem.textContent = error.message;
    problem.hidden = false;
  });
}

async function load() {
  find("#retry").hidden = false;
  const session = await call("GET", "api/team/session");
  pointName = session.point_name;
  timeZone = session.time_zone;
  const [catalogue, discountList] = await Promise.all([
    call("GET", "api/team/performances"),
    call("GET", "api/team/discounts"),
  ]);
  discounts = discountList.discounts ?? [];
  renderDiscounts();
  const performances = catalogue.performances ?? [];
  renderPerformances(performances);
  find("#sales-section").hidden = false;
  find("#retry").hidden = true;
  const sales = await loadSales();
  const hasResumableSale = (sales?.sales ?? []).some((sale) => Boolean(sale.proposal_id));
  const hasWork = performances.length > 0 || hasResumableSale;
  const emptyState = find("#empty-state");
  emptyState.textContent = hasWork
    ? ""
    : "No hay funciones a la venta. Agrégalas en el panel de Butaca.";
  emptyState.hidden = hasWork;
  return hasWork;
}

find("#back-to-performances").addEventListener("click", () => {
  currentPerformance = undefined;
  currentMap = undefined;
  selectedSeats.clear();
  find("#sale-section").hidden = true;
  find("#proposal-confirmation").hidden = true;
  find("#sales-section").hidden = true;
  find("#performances").hidden = false;
  find("#problem").hidden = true;
});

find("#quote-button").addEventListener("click", () =>
  attempt(async () => {
    try {
      const quote = await call("POST", "api/team/quote", requestBody());
      renderQuote(quote);
    } catch (error) {
      if (error.status === 409) await refreshMap();
      if (error.status === 400 && error.message === "Revisa lo que elegiste.")
        await refreshDiscounts();
      throw error;
    }
  }),
);

find("#charge-button").addEventListener("click", () =>
  attempt(async () => {
    if (!currentQuote) throw new Error("Primero calcula el total.");
    find("#charge-button").disabled = true;
    let order;
    try {
      order = await call("POST", "api/team/orders", {
        ...requestBody(),
        quoted_total_cents: currentQuote.total_cents,
      });
    } catch (error) {
      if (error.status === 409 && error.message === "El precio cambió. Revisa el total.") {
        renderQuote(await call("POST", "api/team/quote", requestBody()));
      } else if (error.status === 409) {
        await refreshMap();
      }
      if (error.status === 400 && error.message === "Revisa lo que elegiste.")
        await refreshDiscounts();
      throw error;
    }
    currentProposalID = order.proposal_id;
    find("#proposal-folio").textContent = order.folio;
    find("#sale-section").hidden = true;
    find("#proposal-confirmation").hidden = false;
    refreshSalesInBackground();
  }).finally(() => {
    find("#charge-button").disabled = false;
  }),
);

find("#continue-to-payment").addEventListener("click", () => {
  continueToPayment(currentProposalID);
});

find("#continue-sales").addEventListener("click", () => {
  currentProposalID = undefined;
  find("#proposal-confirmation").hidden = true;
  find("#sales-section").hidden = true;
  find("#performances").hidden = false;
});

find("#refresh-sales").addEventListener("click", () => attempt(loadSales));
find("#quantity").addEventListener("input", () => {
  currentQuote = undefined;
  find("#quote-preview").hidden = true;
  renderSelectedSeats();
});
find("#general-discount").addEventListener("change", () => {
  currentQuote = undefined;
  find("#quote-preview").hidden = true;
});
find("#retry").addEventListener("click", () => attempt(load));

async function start() {
  let hasWork;
  await attempt(async () => {
    hasWork = await load();
  });
  if (hasWork !== false) ready();
}

start();
