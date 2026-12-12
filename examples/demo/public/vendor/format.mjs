// Stands in for an ES-module-only third-party library with a promise-based API.
export function formatTotal(amount, currency) {
  return new Promise((resolve) => {
    setTimeout(() => {
      resolve(new Intl.NumberFormat("en-US", { style: "currency", currency }).format(amount));
    }, 50);
  });
}
