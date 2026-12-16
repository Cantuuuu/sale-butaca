import { attempt, call, pesos, ready, toCents } from "./ui/sale.js";

const find = (selector) => document.querySelector(selector);
const timeZoneNames = {
  "America/Bahia_Banderas": "Bahía de Banderas",
  "America/Cancun": "Cancún",
  "America/Chihuahua": "Chihuahua",
  "America/Ciudad_Juarez": "Ciudad Juárez",
  "America/Hermosillo": "Hermosillo",
  "America/Matamoros": "Matamoros",
  "America/Mazatlan": "Mazatlán",
  "America/Merida": "Mérida",
  "America/Mexico_City": "Ciudad de México",
  "America/Monterrey": "Monterrey",
  "America/Ojinaga": "Ojinaga",
  "America/Tijuana": "Tijuana",
};
let data = { halls: [], shows: [], performances: [], discounts: [], team: [], points: [] };
let gridRows = Array.from({ length: 5 }, () => "11111111");
let selectedZone = "1";
let selectedSalesPerformance;

function add(parent, tag, text, className) {
  const child = document.createElement(tag);
  if (text) child.textContent = text;
  if (className) child.className = className;
  parent.append(child);
  return child;
}

function clearProblem() {
  find("#problem").hidden = true;
}

function formatDate(value) {
  return new Intl.DateTimeFormat("es-MX", {
    dateStyle: "medium",
    timeStyle: "short",
    timeZone: data.time_zone,
  }).format(new Date(value));
}

function renderTimeZones() {
  const select = find("#time-zone");
  select.replaceChildren();
  for (const zone of data.time_zones) {
    const option = add(select, "option", `${timeZoneNames[zone] ?? zone} (${zone})`);
    option.value = zone;
    option.selected = zone === data.time_zone;
  }
}

function zonesUsed(rows) {
  const zones = new Set();
  for (const row of rows) {
    for (const cell of row) if (cell !== ".") zones.add(Number(cell));
  }
  return Array.from(zones).sort((a, b) => a - b);
}

function renderZoneTools() {
  const tools = find("#zone-tools");
  tools.replaceChildren();
  for (const zone of ["1", "2", "3", "4", "5", "6", "7", "8", "9", "."]) {
    const button = add(tools, "button", zone === "." ? "Pasillo" : `Zona ${zone}`, "secondary");
    button.type = "button";
    button.setAttribute("aria-pressed", String(zone === selectedZone));
    button.addEventListener("click", () => {
      selectedZone = zone;
      renderZoneTools();
    });
  }
}

function currentZoneNames() {
  const names = {};
  for (const input of find("#zone-names").querySelectorAll("input[data-zone]")) {
    names[Number(input.dataset.zone)] = input.value;
  }
  return names;
}

function renderZoneNames() {
  const container = find("#zone-names");
  const saved = currentZoneNames();
  container.replaceChildren();
  for (const zone of zonesUsed(gridRows)) {
    const label = add(container, "label", null, "zone-name");
    label.append(document.createTextNode(`Nombre de zona ${zone}`));
    const input = add(label, "input");
    input.dataset.zone = String(zone);
    input.maxLength = 20;
    input.required = true;
    input.value = saved[zone] ?? (zone === 1 ? "General" : `Zona ${zone}`);
  }
}

function renderGrid() {
  const grid = find("#grid-editor");
  grid.replaceChildren();
  gridRows.forEach((cells, rowIndex) => {
    const row = add(grid, "div", null, "edit-row");
    add(row, "span", rowLabel(rowIndex), "row-label");
    for (const [position, zone] of Array.from(cells).entries()) {
      const button = add(
        row,
        "button",
        zone === "." ? "·" : zone,
        `edit-cell${zone === "." ? " aisle" : ""}`,
      );
      button.type = "button";
      button.setAttribute(
        "aria-label",
        `Fila ${rowLabel(rowIndex)}, lugar ${position + 1}, ${zone === "." ? "pasillo" : `zona ${zone}`}`,
      );
      button.addEventListener("click", () => {
        const rowCells = Array.from(gridRows[rowIndex]);
        rowCells[position] = selectedZone;
        gridRows[rowIndex] = rowCells.join("");
        renderGrid();
        renderZoneNames();
      });
    }
  });
}

function rowLabel(index) {
  let name = "";
  for (let number = index + 1; number > 0; number = Math.floor((number - 1) / 26)) {
    name = String.fromCharCode(65 + ((number - 1) % 26)) + name;
  }
  return name;
}

function updateGridSize() {
  const rows = Math.min(30, Math.max(1, Number(find("#row-count").value) || 1));
  const places = Math.min(40, Math.max(1, Number(find("#seats-per-row").value) || 1));
  gridRows = Array.from({ length: rows }, (_, index) =>
    (gridRows[index] ?? "").slice(0, places).padEnd(places, "1"),
  );
  renderGrid();
  renderZoneNames();
}

function toggleHallType() {
  const seated = find("#hall-type").value === "seated";
  const seatedFields = find("#seated-fields");
  const capacityField = find("#capacity-field");
  seatedFields.hidden = !seated;
  capacityField.hidden = seated;
  for (const input of seatedFields.querySelectorAll("input")) input.disabled = !seated;
  for (const input of capacityField.querySelectorAll("input")) input.disabled = seated;
}

function resetHallForm() {
  find("#hall-form").reset();
  find("#hall-id").value = "";
  find("#row-count").value = "5";
  find("#seats-per-row").value = "8";
  find("#hall-capacity").value = "100";
  find("#save-hall").textContent = "Guardar sala";
  find("#cancel-hall-edit").hidden = true;
  gridRows = Array.from({ length: 5 }, () => "11111111");
  selectedZone = "1";
  renderZoneTools();
  renderGrid();
  renderZoneNames();
  toggleHallType();
}

function editHall(hall) {
  find("#hall-id").value = hall.id;
  find("#hall-name").value = hall.name;
  find("#hall-type").value = hall.type;
  find("#hall-capacity").value = String(hall.capacity);
  if (hall.type === "seated") {
    gridRows = (hall.rows ?? []).map((row) => row.cells);
    find("#row-count").value = String(gridRows.length);
    find("#seats-per-row").value = String(Math.max(...gridRows.map((row) => row.length), 1));
  } else {
    find("#row-count").value = "5";
    find("#seats-per-row").value = "8";
    gridRows = [];
    updateGridSize();
  }
  selectedZone = "1";
  renderZoneTools();
  if (hall.type === "seated") {
    renderGrid();
    renderZoneNames();
  }
  for (const zone of hall.zones) {
    const input = find(`#zone-names input[data-zone="${zone.number}"]`);
    if (input) input.value = zone.name;
  }
  find("#save-hall").textContent = "Guardar cambios";
  find("#cancel-hall-edit").hidden = false;
  toggleHallType();
  find("#hall-form").scrollIntoView({ block: "start" });
}

function renderHalls() {
  const container = find("#halls");
  container.replaceChildren();
  for (const hall of data.halls) {
    const card = add(container, "article", null, "hall-card");
    add(card, "h3", hall.name);
    const description =
      hall.type === "general"
        ? `Cupo general: ${hall.capacity}`
        : `${hall.rows.length} filas · ${hall.zones.map((zone) => `${zone.number}: ${zone.name}`).join(" · ")}`;
    add(card, "p", description, "muted");
    const edit = add(card, "button", "Editar", "secondary");
    edit.type = "button";
    edit.addEventListener("click", () => editHall(hall));
    const duplicate = add(card, "button", "Duplicar", "secondary");
    duplicate.type = "button";
    duplicate.addEventListener("click", () =>
      attempt(async () => {
        const name = `${hall.name} copia`.slice(0, 40);
        await call("POST", `api/panel/halls/${hall.id}/duplicate`, { name });
        await load();
      }),
    );
  }
}

function renderShows() {
  const container = find("#shows");
  container.replaceChildren();
  for (const show of data.shows) add(container, "p", show.title, "show-card");
  const select = find("#performance-show");
  select.replaceChildren();
  for (const show of data.shows) {
    const option = add(select, "option", show.title);
    option.value = show.id;
  }
}

function renderTeamMembers() {
  const container = find("#team-members");
  container.replaceChildren();
  const members = data.team ?? [];
  if (members.length === 0) {
    add(container, "p", "Aún no hay actividad del equipo.", "muted");
    return;
  }
  for (const member of members) {
    const card = add(container, "article", null, "team-sale-card");
    add(card, "h3", member.name || "Sin nombre");
    add(card, "p", `Abrió la taquilla el ${formatDate(member.last_seen)}`, "muted");
    add(card, "p", `Vendió ${member.sold_tickets} · Dejó pasar ${member.admitted_tickets}`);
    const form = add(card, "form", null, "inline-form");
    const label = add(form, "label", "Nombre");
    const input = add(label, "input");
    input.maxLength = 40;
    input.value = member.name ?? "";
    const save = add(form, "button", "Guardar nombre", "secondary");
    save.type = "submit";
    form.addEventListener("submit", (event) => {
      event.preventDefault();
      attempt(async () => {
        await call("PUT", `api/panel/team/${encodeURIComponent(member.key)}`, {
          name: input.value,
        });
        await load();
      });
    });
  }
}

function renderPanelPoints() {
  const container = find("#panel-points");
  container.replaceChildren();
  const points = data.points ?? [];
  if (points.length === 0) {
    add(container, "p", "Aún no hay actividad en tus QR.", "muted");
    return;
  }
  for (const point of points) {
    const card = add(container, "article", null, "team-sale-card");
    add(card, "h3", point.name);
    add(card, "p", `Última actividad: ${formatDate(point.last_seen)}`, "muted");
    const label = add(card, "label", "Obra");
    const select = add(label, "select");
    const unlinked = add(select, "option", "Sin obra");
    unlinked.value = "";
    for (const show of data.shows) {
      const option = add(select, "option", show.title);
      option.value = show.id;
    }
    select.value = point.show_id ?? "";
    select.addEventListener("change", () =>
      attempt(async () => {
        await call("PUT", `api/panel/points/${point.point_id}/show`, {
          show_id: select.value || null,
        });
        await load();
      }),
    );
  }
}

function resetDiscountForm() {
  find("#discount-form").reset();
  find("#discount-id").value = "";
  find("#save-discount").textContent = "Agregar descuento";
  find("#cancel-discount-edit").hidden = true;
}

function editDiscount(discount) {
  find("#discount-id").value = discount.id;
  find("#discount-name").value = discount.name;
  find("#discount-percent").value = String(discount.percent);
  find("#save-discount").textContent = "Guardar cambios";
  find("#cancel-discount-edit").hidden = false;
  find("#discount-form").scrollIntoView({ block: "start" });
}

function renderDiscounts() {
  const container = find("#discounts");
  container.replaceChildren();
  for (const discount of data.discounts ?? []) {
    const card = add(container, "article", null, "function-card");
    add(card, "h3", discount.name);
    add(card, "p", `${discount.percent}% · ${discount.active ? "Activo" : "Inactivo"}`, "muted");
    const edit = add(card, "button", "Editar", "secondary");
    edit.type = "button";
    edit.addEventListener("click", () => editDiscount(discount));
    const toggle = add(card, "button", discount.active ? "Desactivar" : "Activar", "secondary");
    toggle.type = "button";
    toggle.addEventListener("click", () =>
      attempt(async () => {
        await call("PATCH", `api/panel/discounts/${discount.id}/active`, {
          active: !discount.active,
        });
        await load();
      }),
    );
  }
}

function renderHallSelect() {
  const select = find("#performance-hall");
  select.replaceChildren();
  for (const hall of data.halls) {
    const option = add(select, "option", hall.name);
    option.value = hall.id;
  }
  renderPrices();
}

function renderPrices() {
  const container = find("#prices");
  container.replaceChildren();
  const hall = data.halls.find((one) => one.id === find("#performance-hall").value);
  for (const zone of hall?.zones ?? []) {
    const label = add(container, "label", null);
    label.append(document.createTextNode(`${zone.name}, en pesos`));
    const input = add(label, "input");
    input.type = "number";
    input.min = "1";
    input.max = "50000";
    input.step = "0.01";
    input.value = "100.00";
    input.required = true;
    input.dataset.zone = String(zone.number);
  }
}

function renderPerformances() {
  const container = find("#performances");
  container.replaceChildren();
  for (const performance of data.performances) {
    const card = add(container, "article", null, "function-card");
    add(card, "h3", performance.show_title);
    add(card, "p", `${performance.hall_name} · ${formatDate(performance.starts_at)}`, "muted");
    add(
      card,
      "p",
      performance.prices
        .map((price) => `${price.zone_name}: ${pesos(price.amount_cents)}`)
        .join(" · "),
    );
    if (performance.status === "cancelled") add(card, "p", "Función cancelada.", "muted");
    const view = add(card, "button", "Ver vendidos", "secondary");
    view.type = "button";
    view.addEventListener("click", () => attempt(() => loadSales(performance.id)));
    if (performance.status === "on_sale") {
      const cancel = add(card, "button", "Cancelar función", "secondary");
      cancel.type = "button";
      cancel.addEventListener("click", () =>
        attempt(async () => {
          if (!window.confirm("¿Cancelar esta función? Podrás marcar sus pagos para devolución."))
            return;
          await call("POST", `api/panel/performances/${performance.id}/cancel`);
          await load();
        }),
      );
    }
  }
}

async function loadSales(id) {
  selectedSalesPerformance = id;
  const sales = await call("GET", `api/panel/performances/${id}`);
  find("#sold-count").textContent = `${sales.sold_count} boletos vendidos`;
  find("#admission-count").textContent = `Entraron ${sales.admitted_count} de ${sales.sold_count}`;
  find("#report-status").textContent =
    sales.status === "cancelled" ? "Función cancelada." : "Función a la venta.";
  find("#paid-sales").textContent =
    `${sales.paid_count} boletos · ${pesos(sales.paid_total_cents)}`;
  find("#outside-sales").textContent =
    `${sales.outside_count} boletos · ${pesos(sales.outside_total_cents)}`;
  const tickets = find("#sold-tickets");
  tickets.replaceChildren();
  if ((sales.tickets ?? []).length === 0) {
    add(tickets, "p", "Aún no hay boletos pagados.", "muted");
  } else {
    for (const ticket of sales.tickets) {
      const channel = ticket.status === "outside" ? "Efectivo" : "Pagado con SALE";
      const discount =
        ticket.discount_percent > 0
          ? ` · Descuento ${ticket.discount_name} ${ticket.discount_percent}%`
          : "";
      add(
        tickets,
        "p",
        `Folio ${ticket.folio} · ${ticket.label} · ${channel} · ${pesos(ticket.price_cents)}${discount}`,
      );
    }
  }
  const points = find("#sales-by-point");
  points.replaceChildren();
  if ((sales.by_point ?? []).length === 0) {
    add(points, "p", "Aún no hay ventas.", "muted");
  } else {
    for (const point of sales.by_point) {
      add(
        points,
        "p",
        `${point.name} · ${point.tickets} boletos · SALE ${pesos(point.sale_cents)} · Efectivo ${pesos(point.outside_cents)}`,
      );
    }
  }
  const members = find("#sales-by-member");
  members.replaceChildren();
  if ((sales.by_member ?? []).length === 0) {
    add(members, "p", "Aún no hay ventas del equipo.", "muted");
  } else {
    for (const member of sales.by_member) {
      add(
        members,
        "p",
        `${member.name} · Vendió ${member.sold_tickets} por ${pesos(member.sold_cents)} · Dejó pasar ${member.admitted}`,
      );
    }
  }
  const discounts = find("#sales-by-discount");
  discounts.replaceChildren();
  if ((sales.by_discount ?? []).length === 0) {
    add(discounts, "p", "Aún no hay boletos con descuento.", "muted");
  } else {
    for (const discount of sales.by_discount) {
      add(discounts, "p", `${discount.name} ${discount.percent}% · ${discount.tickets} boletos`);
    }
  }
  const list = find("#needs-seat");
  list.replaceChildren();
  if (sales.status === "cancelled" && (sales.needs_seat ?? []).length > 0) {
    add(list, "p", "La función está cancelada. Revisa las devoluciones.", "muted");
  } else if ((sales.needs_seat ?? []).length === 0) {
    add(list, "p", "No hay pedidos que necesiten butaca.", "muted");
  } else {
    for (const order of sales.needs_seat) {
      const card = add(list, "article", null, "team-sale-card");
      add(card, "h4", `Folio ${order.folio} · ${order.missing_seats} sin butaca`);
      add(card, "p", `Total ${pesos(order.total_cents)}`);
      for (const ticket of order.tickets ?? []) {
        const ticketRow = add(card, "div", null, "inline-form");
        add(ticketRow, "p", `Boleto sin butaca · ${ticket.zone_name}`);
        const choose = add(ticketRow, "button", "Elegir butaca", "secondary");
        choose.type = "button";
        const mapContainer = add(card, "div", null, "seat-map");
        mapContainer.hidden = true;
        choose.addEventListener("click", () =>
          attempt(async () => {
            const map = await call("GET", `api/panel/performances/${id}/map`);
            mapContainer.hidden = false;
            renderReassignmentMap(mapContainer, map, ticket, id);
          }),
        );
      }
      const requestRefund = add(card, "button", "Devolverle", "secondary");
      requestRefund.type = "button";
      requestRefund.addEventListener("click", () =>
        attempt(async () => {
          await call("POST", `api/panel/orders/${order.order_id}/refund-request`);
          await loadSales(id);
        }),
      );
    }
  }
  renderRefunds("refunds-pending", sales.refunds, false);
  renderRefunds("refunds-done", sales.refunds, true);
  find("#sales-detail").hidden = false;
}

function renderReassignmentMap(container, map, ticket, performanceID) {
  container.replaceChildren();
  for (const row of map.rows ?? []) {
    const rowElement = add(container, "div", null, "map-row");
    add(rowElement, "span", row.label, "row-label");
    for (const cell of row.cells) {
      if (cell.aisle) {
        add(rowElement, "span", "", "aisle");
        continue;
      }
      const label = `${cell.label} · ${pesos(cell.amount_cents)}`;
      const seat = add(rowElement, "button", label, "seat");
      seat.type = "button";
      seat.disabled = !cell.available;
      seat.setAttribute(
        "aria-label",
        `Fila ${row.label}, butaca ${cell.label}, zona ${cell.zone_name}, ${pesos(cell.amount_cents)}${cell.available ? "" : ", ocupada"}`,
      );
      if (cell.available && cell.seat_id) {
        seat.addEventListener("click", () =>
          attempt(async () => {
            await call("POST", `api/panel/tickets/${ticket.ticket_id}/seat`, {
              seat_id: cell.seat_id,
            });
            await loadSales(performanceID);
          }),
        );
      }
    }
  }
}

function renderRefunds(selector, refunds, refunded) {
  const container = find(`#${selector}`);
  container.replaceChildren();
  const list = (refunds ?? []).filter((order) => Boolean(order.refunded_at) === refunded);
  if (list.length === 0) {
    add(
      container,
      "p",
      refunded ? "Aún no hay devoluciones registradas." : "No hay pedidos por devolver.",
      "muted",
    );
    return;
  }
  for (const order of list) {
    const card = add(container, "article", null, "team-sale-card");
    const method = order.method === "outside" ? "Efectivo" : "Pagado con SALE";
    add(
      card,
      "p",
      `Folio ${order.folio} · ${method} · ${pesos(order.paid_amount_cents)} · ${order.point_name} · ${formatDate(order.paid_at)}`,
    );
    if (!refunded) {
      const mark = add(card, "button", "Ya le devolví", "secondary");
      mark.type = "button";
      mark.addEventListener("click", () =>
        attempt(async () => {
          await call("POST", `api/panel/orders/${order.order_id}/refunded`);
          await loadSales(selectedSalesPerformance);
        }),
      );
    } else {
      add(card, "p", `Devuelto el ${formatDate(order.refunded_at)}`, "muted");
    }
  }
}

async function load() {
  find("#retry").hidden = false;
  data = await call("GET", "api/panel");
  renderTimeZones();
  renderHalls();
  renderShows();
  renderTeamMembers();
  renderPanelPoints();
  renderDiscounts();
  renderHallSelect();
  renderPerformances();
  find("#retry").hidden = true;
}

find("#time-zone-form").addEventListener("submit", (event) => {
  event.preventDefault();
  attempt(async () => {
    await call("POST", "api/panel/settings", { time_zone: find("#time-zone").value });
    await load();
  });
});

find("#hall-type").addEventListener("change", toggleHallType);
find("#row-count").addEventListener("change", updateGridSize);
find("#seats-per-row").addEventListener("change", updateGridSize);
find("#performance-hall").addEventListener("change", renderPrices);
find("#cancel-hall-edit").addEventListener("click", resetHallForm);
find("#cancel-discount-edit").addEventListener("click", resetDiscountForm);
find("#retry").addEventListener("click", () => attempt(load));

find("#hall-form").addEventListener("submit", (event) => {
  event.preventDefault();
  attempt(async () => {
    clearProblem();
    const type = find("#hall-type").value;
    const zones = {};
    for (const input of find("#zone-names").querySelectorAll("input[data-zone]")) {
      zones[Number(input.dataset.zone)] = input.value;
    }
    const hall = {
      name: find("#hall-name").value,
      type,
      capacity: type === "general" ? Number(find("#hall-capacity").value) : 0,
      rows: type === "seated" ? gridRows : [],
      zones: type === "seated" ? zones : {},
    };
    const id = find("#hall-id").value;
    if (id) await call("PUT", `api/panel/halls/${id}`, hall);
    else await call("POST", "api/panel/halls", hall);
    resetHallForm();
    await load();
  });
});

find("#show-form").addEventListener("submit", (event) => {
  event.preventDefault();
  attempt(async () => {
    await call("POST", "api/panel/shows", { title: find("#show-title").value });
    find("#show-title").value = "";
    await load();
  });
});

find("#discount-form").addEventListener("submit", (event) => {
  event.preventDefault();
  attempt(async () => {
    const id = find("#discount-id").value;
    const discount = {
      name: find("#discount-name").value,
      percent: Number(find("#discount-percent").value),
    };
    if (id) await call("PUT", `api/panel/discounts/${id}`, discount);
    else await call("POST", "api/panel/discounts", discount);
    resetDiscountForm();
    await load();
  });
});

find("#performance-form").addEventListener("submit", (event) => {
  event.preventDefault();
  attempt(async () => {
    const prices = {};
    for (const input of find("#prices").querySelectorAll("input[data-zone]")) {
      prices[Number(input.dataset.zone)] = toCents(input.value);
    }
    await call("POST", "api/panel/performances", {
      show_id: find("#performance-show").value,
      hall_id: find("#performance-hall").value,
      starts_at: find("#starts-at").value,
      prices,
    });
    await load();
  });
});

renderZoneTools();
renderGrid();
renderZoneNames();
toggleHallType();

async function start() {
  await attempt(load);
  ready();
}

start();
