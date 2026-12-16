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
let data = { halls: [], shows: [], performances: [], discounts: [] };
let gridRows = Array.from({ length: 5 }, () => "11111111");
let selectedZone = "1";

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
    const view = add(card, "button", "Ver vendidos", "secondary");
    view.type = "button";
    view.addEventListener("click", () => attempt(() => loadSales(performance.id)));
  }
}

async function loadSales(id) {
  const sales = await call("GET", `api/panel/performances/${id}`);
  find("#sold-count").textContent = `${sales.sold_count} boletos vendidos`;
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
  const list = find("#needs-seat");
  list.replaceChildren();
  if ((sales.needs_seat ?? []).length === 0) {
    add(list, "p", "No hay pedidos que necesiten butaca.", "muted");
  } else {
    for (const order of sales.needs_seat) {
      add(list, "p", `Folio ${order.folio} · ${order.missing_seats} sin butaca`);
    }
  }
  find("#sales-detail").hidden = false;
}

async function load() {
  find("#retry").hidden = false;
  data = await call("GET", "api/panel");
  renderTimeZones();
  renderHalls();
  renderShows();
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
