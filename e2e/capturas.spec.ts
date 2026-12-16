// Las capturas de tu README: corre make capturas. Siembra datos que se vean bien y toma solo el marco de tu módulo.
import { expect, type Page, test } from "@playwright/test";
import { openCustomerScreen, openMerchantScreen } from "./sale";

test.use({ trace: "off" });

const capture = (page: Page, name: string) =>
  page.locator("iframe").screenshot({ path: `../capturas/${name}.png`, animations: "disabled" });

function futureDateTime() {
  const date = new Date(Date.now() + 48 * 60 * 60 * 1000);
  const part = (value: number) => String(value).padStart(2, "0");
  return `${date.getUTCFullYear()}-${part(date.getUTCMonth() + 1)}-${part(date.getUTCDate())}T${part(date.getUTCHours())}:${part(date.getUTCMinutes())}`;
}

test("capturas de las pantallas para el README", async ({ page }) => {
  const stamp = String(Date.now());
  const hallName = `Sala ${stamp}`;
  const showTitle = `La noche ${stamp}`;
  const panel = await openMerchantScreen(page, "butaca");
  await panel.getByLabel("Nombre de la sala").fill(hallName);
  await panel.getByLabel("Filas").fill("5");
  await panel.getByLabel("Lugares por fila").fill("8");
  await panel.getByRole("button", { name: "Guardar sala" }).click();
  await panel.getByLabel("Título de la obra").fill(showTitle);
  await panel.getByRole("button", { name: "Agregar obra" }).click();
  await panel.locator("#performance-show").selectOption({ label: showTitle });
  await panel.locator("#performance-hall").selectOption({ label: hallName });
  await panel.getByLabel("Fecha y hora").fill(futureDateTime());
  await panel.getByLabel("General, en pesos").fill("20.00");
  await panel.getByRole("button", { name: "Crear función" }).click();
  const ownerPerformance = panel.locator("article.function-card").filter({ hasText: showTitle });
  await expect(ownerPerformance.getByRole("button", { name: "Ver vendidos" })).toBeVisible();
  await capture(page, "comercio");

  const customer = await openCustomerScreen(page, "butaca");
  await expect(customer.getByText(showTitle)).toBeVisible();
  const performance = customer.locator("article.function-card").filter({ hasText: showTitle });
  await performance.getByRole("button", { name: "Elegir boletos" }).click();
  await expect(customer.getByRole("button", { name: /Fila A, butaca A1/ })).toBeVisible();
  await capture(page, "cliente");
});
