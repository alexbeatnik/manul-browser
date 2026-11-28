// Page objects over a manul Session: each class is the binding's Page, named
// as pages/ names the page, and assertLoaded() is VERIFY that the page is
// '<name>' — the engine decides whether the page is open.
export { StepFailed } from 'manul-browser';
export { CatalogPage, DashboardPage, FormsPage, LoginPage, WidgetsPage } from './pages.mjs';
