// An ES-module-only library with a promise-based API.
export function formatTotal(amount, currency) {
  return new Promise((resolve) => {
    setTimeout(() => {
      resolve(new Intl.NumberFormat("en-US", { style: "currency", currency }).format(amount));
    }, 20);
  });
}
