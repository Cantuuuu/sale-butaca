import type { Page } from "@playwright/test";
import { expect, test } from "@playwright/test";
import { expectFits, openCustomerScreen, openMerchantScreen, pay } from "./sale";

test.use({ trace: "off" });

function futureDateTime() {
  const date = new Date(Date.now() + 48 * 60 * 60 * 1000);
  const part = (value: number) => String(value).padStart(2, "0");
  return `${date.getUTCFullYear()}-${part(date.getUTCMonth() + 1)}-${part(date.getUTCDate())}T${part(date.getUTCHours())}:${part(date.getUTCMinutes())}`;
}

async function reopenCustomerScreen(page: Page) {
  await page.goto("/p/q/ejemploqrbutaca");
  const phone = page.getByLabel("Tu número de celular");
  if (await phone.isVisible().catch(() => false)) {
    await phone.fill(`55${String(Date.now()).slice(-8)}`);
    await page.getByRole("button", { name: "Continuar" }).click();
  }
  await expect(page.locator("iframe")).toBeVisible();
  const customer = page.frameLocator("iframe");
  await expect(customer.getByRole("heading", { name: "Tus boletos" })).toBeVisible();
  return customer;
}

test("vende dos butacas y las muestra al volver a abrir el QR", async ({
  page,
  browser,
}, testInfo) => {
  const stamp = String(Date.now());
  const hallName = `Sala ${stamp}`;
  const showTitle = `La noche ${stamp}`;
  const ownerContext = await browser.newContext();
  const owner = await ownerContext.newPage();
  const panel = await openMerchantScreen(owner, "butaca");

  await panel.getByLabel("Nombre de la sala").fill(hallName);
  await panel.getByLabel("Filas").fill("2");
  await panel.getByLabel("Lugares por fila").fill("3");
  await panel.getByRole("button", { name: "Zona 2" }).click();
  await panel.getByRole("button", { name: "Fila B, lugar 1, zona 1" }).click();
  await panel.getByRole("button", { name: "Pasillo" }).click();
  await panel.getByRole("button", { name: "Fila A, lugar 3, zona 1" }).click();
  await panel.getByLabel("Filas").fill("3");
  await panel.getByLabel("Filas").press("Tab");
  await panel.getByLabel("Lugares por fila").fill("4");
  await panel.getByLabel("Lugares por fila").press("Tab");
  await expect(panel.getByRole("button", { name: "Fila B, lugar 1, zona 2" })).toBeVisible();
  await expect(panel.getByRole("button", { name: "Fila A, lugar 3, pasillo" })).toBeVisible();
  await expect(panel.getByRole("button", { name: "Fila C, lugar 4, zona 1" })).toBeVisible();
  await panel.getByLabel("Filas").fill("2");
  await panel.getByLabel("Filas").press("Tab");
  await panel.getByLabel("Lugares por fila").fill("2");
  await panel.getByLabel("Lugares por fila").press("Tab");
  await expect(panel.getByRole("button", { name: "Fila B, lugar 1, zona 2" })).toBeVisible();
  await expect(panel.getByRole("button", { name: "Fila A, lugar 3, pasillo" })).toHaveCount(0);
  await panel.getByLabel("Filas").fill("3");
  await panel.getByLabel("Filas").press("Tab");
  await panel.getByLabel("Lugares por fila").fill("4");
  await panel.getByLabel("Lugares por fila").press("Tab");
  await expect(panel.getByRole("button", { name: "Fila B, lugar 1, zona 2" })).toBeVisible();
  await expect(panel.getByRole("button", { name: "Fila C, lugar 4, zona 1" })).toBeVisible();
  await panel.getByRole("button", { name: "Pasillo" }).click();
  await panel.getByRole("button", { name: "Fila A, lugar 3, zona 1" }).click();
  await panel.getByRole("button", { name: "Guardar sala" }).click();
  await expect(panel.getByRole("heading", { name: hallName })).toBeVisible();

  const renamedHall = `${hallName} renovada`;
  await panel
    .locator("#halls article.hall-card")
    .filter({ hasText: hallName })
    .getByRole("button", { name: "Editar" })
    .click();
  await panel.getByLabel("Nombre de la sala").fill(renamedHall);
  await panel.getByRole("button", { name: "Guardar cambios" }).click();
  await expect(panel.getByRole("heading", { name: renamedHall })).toBeVisible();

  await panel.getByLabel("Título de la obra").fill(showTitle);
  await panel.getByRole("button", { name: "Agregar obra" }).click();
  await expect(panel.locator("#shows").getByText(showTitle)).toBeVisible();
  await panel.locator("#performance-show").selectOption({ label: showTitle });
  await panel.locator("#performance-hall").selectOption({ label: renamedHall });
  await panel.getByLabel("Fecha y hora").fill(futureDateTime());
  await panel.getByLabel("General, en pesos").fill("20.00");
  await panel.getByLabel("Zona 2, en pesos").fill("20.00");
  await panel.getByRole("button", { name: "Crear función" }).click();
  const ownerPerformance = panel.locator("article.function-card").filter({ hasText: showTitle });
  await expect(ownerPerformance.getByRole("button", { name: "Ver vendidos" })).toBeVisible();

  const customer = await openCustomerScreen(page, "butaca");
  await expect(customer.getByText(showTitle)).toBeVisible();
  const customerPerformance = customer
    .locator("article.function-card")
    .filter({ hasText: showTitle });
  await customerPerformance.getByRole("button", { name: "Elegir boletos" }).click();
  await expect(customer.locator("#seat-selection")).toBeVisible();
  await customer.getByRole("button", { name: "Ver otras funciones" }).click();
  await expect(customer.locator("#seat-selection")).toBeHidden();
  await customerPerformance.getByRole("button", { name: "Elegir boletos" }).click();
  await customer.getByRole("button", { name: /Fila A, butaca A1/ }).click();
  await customer.getByRole("button", { name: /Fila A, butaca A2/ }).click();
  await customer.getByRole("button", { name: "Seguir con $40.00" }).click();
  await pay(page);

  const salesButton = ownerPerformance.getByRole("button", { name: "Ver vendidos" });
  await expect
    .poll(
      async () => {
        await salesButton.click();
        return panel.locator("#sold-count").innerText();
      },
      { timeout: 30_000 },
    )
    .toBe("2 boletos vendidos");

  let customerTickets = await reopenCustomerScreen(page);
  await expect
    .poll(
      async () => {
        customerTickets = await reopenCustomerScreen(page);
        return customerTickets.getByRole("img", { name: /QR de boleto/ }).count();
      },
      { timeout: 30_000, intervals: [500, 1000, 2000] },
    )
    .toBe(2);
  await expect(customerTickets.getByRole("heading", { name: "Tus boletos" })).toBeVisible();
  await expect(customerTickets.locator(".ticket-card p")).toHaveText([
    "Zona 1: General · $20.00",
    "Zona 1: General · $20.00",
  ]);
  const ticketScreenshot = testInfo.outputPath("butaca-tus-boletos.png");
  await customerTickets.locator("#my-orders").screenshot({
    path: ticketScreenshot,
    mask: [customerTickets.getByRole("img", { name: /QR de boleto/ })],
  });

  const otherContext = await browser.newContext();
  const other = await otherContext.newPage();
  const otherCustomer = await openCustomerScreen(other, "butaca");
  const otherPerformance = otherCustomer
    .locator("article.function-card")
    .filter({ hasText: showTitle });
  await otherPerformance.getByRole("button", { name: "Elegir boletos" }).click();
  const occupied = otherCustomer.getByRole("button", { name: /Fila A, butaca A1/ });
  await expect(occupied).toBeDisabled();
  const occupiedScreenshot = testInfo.outputPath("butaca-mapa-ocupado.png");
  await otherCustomer.locator("#seat-selection").screenshot({ path: occupiedScreenshot });

  await expectFits(page, "Tus boletos");
  await expectFits(owner, "Tu cartelera");
  await ownerContext.close();
  await otherContext.close();
});

test("al editar una sala general prepara un mapa de cinco por ocho", async ({ browser }) => {
  const ownerContext = await browser.newContext();
  const owner = await ownerContext.newPage();
  const panel = await openMerchantScreen(owner, "butaca");
  const hallName = `Cupo ${Date.now()}`;

  await panel.getByLabel("Nombre de la sala").fill(hallName);
  await panel.locator("#hall-type").selectOption("general");
  await panel.getByLabel("Lugares disponibles").fill("12");
  await panel.getByRole("button", { name: "Guardar sala" }).click();
  await expect(panel.getByRole("heading", { name: hallName })).toBeVisible();

  await panel
    .locator("#halls article.hall-card")
    .filter({ hasText: hallName })
    .getByRole("button", { name: "Editar" })
    .click();
  await panel.locator("#hall-type").selectOption("seated");
  await expect(panel.getByLabel("Filas")).toHaveValue("5");
  await expect(panel.getByLabel("Lugares por fila")).toHaveValue("8");
  await expect(panel.getByRole("button", { name: "Fila E, lugar 8, zona 1" })).toBeVisible();
  await expectFits(owner, "Tu cartelera");
  await ownerContext.close();
});
