import { localReturnPath } from "./returnPath";
import { biggestDiscountFirst, compareCents, cents, decimal, formatCents, moneyJSON, bounds, roundedRatio } from "./money";
import { useEffect, useRef, useState } from "react";
import type { FormEvent } from "react";
import AdminDashboard from "./AdminDashboard";

type ApiStatus = "checking" | "online" | "offline";
type RequestStatus = "loading" | "ready" | "error";
type AuthStatus = "checking" | "signed-in" | "signed-out" | "error";

type Offer = {
  id: string;
  seller: string;
  price: bigint;
  currency: string;
  region: string;
  delivery: string;
};
type PricePoint = { price: bigint | null; lowestPrice: bigint | null; averagePrice: bigint | null; highestPrice: bigint | null; available: boolean; currency: string; recordedAt: string };
type PriceStats = { observations: number; currentLowest: bigint | null; currentHighest: bigint | null; currentAverage: bigint | null; historicalLowest: bigint | null; historicalHighest: bigint | null; averageRecordedPrice: bigint | null; previousRecordedPrice: bigint | null; percentageChange: number | null };
type ComparedOffer = Offer & { previousPrice: bigint | null; priceChangePercent: number | null; available: boolean; sellerRating: number | null };
type ProductReview = { id: number; reviewer: string; rating: number; title: string; body: string; createdAt: string };
type EligibleReviewPurchase = { itemId: number; orderId: string; purchasedAt: string };
type ProductReviewsResponse = { averageRating: number | null; reviewCount: number; reviews: ProductReview[]; eligiblePurchases: EligibleReviewPurchase[]; signedIn: boolean };

async function readReviewResponse<T>(response: Response): Promise<T> {
  const raw = await response.text();
  let value: unknown;
  try { value = JSON.parse(raw); }
  catch {
    if (response.status === 404) throw new Error("The reviews API is not active yet. Restart the Go API and refresh this page.");
    throw new Error("The reviews API returned an unexpected response. Restart the Go API and refresh this page.");
  }
  if (!response.ok) {
    const message = value && typeof value === "object" && "error" in value && typeof value.error === "string" ? value.error : "Could not complete the review request";
    throw new Error(message);
  }
  return value as T;
}

type Product = {
  slug: string;
  name: string;
  category: string;
  platform: string;
  region: string;
  price: bigint;
  currency: string;
  cover: string;
  description: string;
  offers: Offer[];
  imageUrl?: string;
};
// Guard against responses cached before public names were introduced.
function publicSeller(name: string) {
  return name && !name.includes("@") ? name : "Seller";
}

type TopSeller = { name: string; offerCount: number; products: Product[] };

type HomepageItem = { title: string; description: string; icon: string; href: string; theme: string };
type HomepageBlock = {
  id: string;
  kind: string;
  position: number;
  eyebrow: string;
  title: string;
  accentText: string;
  description: string;
  ctaLabel: string;
  ctaHref: string;
  theme: string;
  items: HomepageItem[];
  products: Product[];
  imageUrl?: string;
  imageAlt?: string;
};

type CartLine = { productSlug: string; offerId: string };
type OrderItem = { productName: string; platform: string; seller: string; region: string; price: bigint; currency: string; key: string };
type Order = { orderId: string; email: string; total: bigint; currency: string; balance: bigint; items: OrderItem[] };
type Account = { id: number; email: string; role: "buyer" | "key_seller" | "admin"; balance: bigint };
type SellerListing = { id: string; product: string; platform: string; region: string; price: bigint; currency: string; delivery: string; quantity: number };
type SellerSale = { orderId: string; product: string; platform: string; region: string; price: bigint; currency: string; soldAt: string };
type WalletTransaction = { kind: string; amount: bigint; createdAt: string };
type ActivityItem = { id: number; reportId?: number; productName: string; platform: string; seller: string; region: string; price: bigint; currency: string; reportStatus?: string; reportNote?: string };
type ActivityOrder = { orderId: string; total: bigint; currency: string; status: string; createdAt: string; items: ActivityItem[] };
type RetrievedOrderKey = { id: number; productName: string; key: string };
type AdminReport = { id: number; orderId: string; buyer: string; product: string; platform: string; seller: string; region: string; price: bigint; currency: string; issueType: string; message: string; status: string; adminNote: string; createdAt: string; updatedAt: string };
type WishlistItem = { id: number; slug: string; name: string; platform: string; region: string; cover: string; imageUrl?: string; price: bigint; currency: string; available: boolean; targetPrice: bigint | null; notifyOnPriceDrop: boolean; notifyOnAvailability: boolean; addedAt: string; previousPrice: bigint | null; lowestPrice: bigint | null; highestPrice: bigint | null; averagePrice: bigint | null; history: { price: bigint; recordedAt: string }[]; offers: Offer[] };
type SiteNotification = { id: number; kind: string; title: string; message: string; productSlug: string; isRead: boolean; createdAt: string };
type SearchSuggestions = { products: Product[]; popular: string[] };

const cartStorageKey = "eneba-demo-cart-v1";
const localeStorageKey = "eneba-demo-locale-v1";
type SiteLanguage = "en" | "lt";
type SiteCurrency = "EUR" | "USD" | "GBP";
type LocaleSettings = { language: SiteLanguage; currency: SiteCurrency };
const navigation = [
  { label: "Categories", href: "/store?category=games" },
  { label: "Cheap games", href: "/store?category=games&sort=price-low" },
  { label: "Software", href: "/store?category=software" },
  { label: "Gift cards", href: "/store?category=gift-cards" },
  { label: "Top-ups", href: "/store?category=top-ups" },
];
const menuLinks: Record<string, string> = {
  "Games": "/store?category=games", "Gaming eCards": "/store?category=gift-cards", "eGift Cards": "/store?category=gift-cards",
  "E-money": "/store?category=top-ups", "Steam": "/store?platform=PC", "PlayStation": "/store?platform=PlayStation+5",
  "Xbox": "/store?platform=Xbox+Series+X%7CS", "Nintendo": "/store?platform=Nintendo+Switch",
};
const ltLabels: Record<string, string> = {
  "Categories": "Kategorijos", "Cheap games": "Pigūs žaidimai", "Software": "Programinė įranga", "Gift cards": "Dovanų kortelės", "Top-ups": "Papildymai", "Giveaway": "Dovanos",
  "Search for games, top-ups and more": "Ieškoti žaidimų, papildymų ir kt.", "Matching games": "Atitinkantys žaidimai", "Explore games": "Atraskite žaidimus", "Most searched": "Dažniausiai ieškoma",
  "Wishlist": "Norų sąrašas", "Activity": "Veikla", "Settings": "Nustatymai", "My wallet": "Mano piniginė", "Seller dashboard": "Pardavėjo skydelis", "Admin panel": "Administratoriaus skydelis", "Sign out": "Atsijungti", "Sign in": "Prisijungti", "Register": "Registruotis",
  "Filters": "Filtrai", "Platform": "Platforma", "Region": "Regionas", "Sort by": "Rikiuoti", "Recommended": "Rekomenduojama", "Price: low to high": "Kaina: nuo mažiausios", "Price: high to low": "Kaina: nuo didžiausios", "Name": "Pavadinimas",
  "Games": "Žaidimai", "Cheapest games": "Pigiausi žaidimai", "All games": "Visi žaidimai",
  "A universe of games": "Žaidimų visata", "Your next favorite": "Kitas mėgstamiausias", "is closer.": "jau čia.", "Explore the marketplace and discover your next adventure.": "Atraskite žaidimus ir kitą savo nuotykį.", "Explore the store": "Naršyti parduotuvę",
  "Popular categories": "Populiarios kategorijos", "Find your next favorite": "Atraskite kitą mėgstamiausią", "Recommended for you": "Rekomenduojama jums", "See all": "Žiūrėti viską", "The marketplace": "Prekyvietė",
  "Gaming eCards": "Žaidimų dovanų kortelės", "eGift Cards": "Dovanų kortelės", "E-money": "Elektroniniai pinigai", "Steam": "Steam", "PlayStation": "PlayStation", "Xbox": "Xbox", "Nintendo": "Nintendo",
  "Store & search": "Parduotuvė ir paieška", "Browse a focused catalog and find the right game.": "Naršykite katalogą ir raskite tinkamą žaidimą.", "Compare offers": "Palyginkite pasiūlymus", "Compare sellers, platforms, regions, and prices.": "Palyginkite pardavėjus, platformas, regionus ir kainas.", "Easy checkout": "Paprastas atsiskaitymas", "Complete a demo purchase and view your sample order.": "Atlikite bandomąjį pirkimą ir peržiūrėkite užsakymą.",
  "Browse digital game keys across the platforms in our sample catalog.": "Naršykite skaitmeninius žaidimų raktus iš mūsų katalogo.", "Software listings will appear here when they are added to the catalog.": "Programinės įrangos pasiūlymai bus rodomi, kai bus įtraukti į katalogą.", "Gift card listings will appear here when they are added to the catalog.": "Dovanų kortelių pasiūlymai bus rodomi, kai bus įtraukti į katalogą.", "Top-up listings will appear here when they are added to the catalog.": "Papildymų pasiūlymai bus rodomi, kai bus įtraukti į katalogą.", "Giveaway offers will appear here when a promotion is active.": "Dovanų pasiūlymai bus rodomi, kai vyks akcija.",
  "Compare game keys by platform, region and price.": "Palyginkite žaidimų raktus pagal platformą, regioną ir kainą.", "THE MARKETPLACE": "PREKYVIETĖ", "All platforms": "Visos platformos", "All regions": "Visi regionai", "More filters can be added as the catalog grows.": "Plečiantis katalogui atsiras daugiau filtrų.", "No products match these filters.": "Pagal šiuos filtrus produktų nerasta.", "Browse games": "Naršyti žaidimus",
  "No software available yet.": "Programinės įrangos pasiūlymų dar nėra.", "No gift cards available yet.": "Dovanų kortelių pasiūlymų dar nėra.", "No top-ups available yet.": "Papildymų pasiūlymų dar nėra.", "No giveaway available yet.": "Šiuo metu dovanų akcijų nėra.", "No games available yet.": "Žaidimų pasiūlymų dar nėra.",
};

function readLocaleSettings(): LocaleSettings {
  try {
    const saved = JSON.parse(localStorage.getItem(localeStorageKey) || "null") as Partial<LocaleSettings> | null;
    return { language: saved?.language === "lt" ? "lt" : "en", currency: saved?.currency === "USD" || saved?.currency === "GBP" ? saved.currency : "EUR" };
  } catch { return { language: "en", currency: "EUR" }; }
}

function translate(label: string) {
  return readLocaleSettings().language === "lt" ? (ltLabels[label] || label) : label;
}

function formatPrice(amount: bigint, currency: string) {
  const preferences = readLocaleSettings();
  const rates: Record<SiteCurrency, bigint> = { EUR: 100n, USD: 108n, GBP: 85n };
  const sourceCurrency = currency in rates ? currency as SiteCurrency : "EUR";
  const converted = roundedRatio(amount, rates[preferences.currency], rates[sourceCurrency]);
  const locale = preferences.language === "lt" ? "lt-LT" : preferences.currency === "GBP" ? "en-GB" : "en-US";
  return formatCents(converted, preferences.currency, locale);
}

function getCart(): CartLine[] {
  try {
    const saved: unknown = JSON.parse(localStorage.getItem(cartStorageKey) || "[]");
    if (!Array.isArray(saved)) return [];
    return saved.filter((item): item is CartLine =>
      item !== null &&
      typeof item === "object" &&
      typeof item.productSlug === "string" &&
      typeof item.offerId === "string"
    );
  } catch {
    return [];
  }
}

function saveCart(items: CartLine[]) {
  localStorage.setItem(cartStorageKey, JSON.stringify(items));
  window.dispatchEvent(new Event("cartchange"));
}

function useApiStatus(): ApiStatus {
  const [status, setStatus] = useState<ApiStatus>("checking");

  useEffect(() => {
    fetch("/api/health")
      .then((response) => {
        if (!response.ok) throw new Error("API request failed");
        return response.json();
      })
      .then((data: { status: string }) => setStatus(data.status === "ok" ? "online" : "offline"))
      .catch(() => setStatus("offline"));
  }, []);

  return status;
}

const symbols: Record<string,string> = {
  region:"M22 12a10 10 0 1 1-20 0 10 10 0 0 1 20 0M7 12l4 4 7-8",
  key:"M10 11a6 6 0 1 1 4 4l-3 3H8v3H3v-4zM17 7h.1",
  search:"M21 21l-6-6 M17 10a7 7 0 1 1-14 0 7 7 0 0 1 14 0",
  menu:"M2 5h20M2 12h20M2 19h20",
  cart:"M1 3h3l3 13h12l3-10H5M10 20a1 1 0 1 1-2 0 1 1 0 0 1 2 0M19 20a1 1 0 1 1-2 0 1 1 0 0 1 2 0",
  heart:"M12 21L3.5 12C-2 5 7 0 12 6C17 0 26 5 20.5 12Z",
  user:"M22 12a10 10 0 1 1-20 0 10 10 0 0 1 20 0M15.5 9a3.5 3.5 0 1 1-7 0 3.5 3.5 0 0 1 7 0M5 19q7-10 14 0",
  bell:"M4 17h16l-2-4V9a6 6 0 0 0-12 0v4zM10 20q2 3 4 0M12 2v1",
  Games:"M7 6h10q4 0 5 11q0 5-6-1H8q-6 6-6 1Q3 6 7 6ZM6 11h4M8 9v4M15 12h.2M18 10h.2",
  "Gaming eCards":"M2 5h20v14H2zM2 9h20M6 15h4",
  "eGift Cards":"M2 9h20v4H2zM4 13v8h16v-8M12 21V9C-2 6 10-3 12 9C26 6 14-3 12 9",
  "E-money":"M21 7H3v14h18zM3 7l15-5v5M21 12h-6v4h6",
  Steam:"M2 12l7 3 5-7a4 4 0 1 1 4 5l-6 5q-3 4-6-1L2 15M19 9a1.5 1.5 0 1 1-3 0 1.5 1.5 0 0 1 3 0",
  PlayStation:"M10 21V3q10 2 7 10l-3-1V7M7 14q-11 4 0 5M14 16q14-3 0 4",
  Xbox:"M22 12a10 10 0 1 1-20 0 10 10 0 0 1 20 0M5 5Q12 6 20 18M19 5Q12 6 4 18",
  Nintendo:"M10 2H8Q3 2 3 8v8q0 6 7 6ZM14 2q7 0 7 6v8q0 6-7 6ZM6 8h1M17 15h1"
};
function Icon({name}:{name:string}) {
  return <svg aria-hidden="true" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" strokeLinejoin="round"><path d={symbols[name] || symbols.Games}/></svg>;
}

function BrandMark() {
  return <svg className="market-mark" viewBox="0 0 48 48" aria-hidden="true">
    {["#ffaf33","#ff3578","#36f5c2"].map((fill,i) =>
      <path key={fill} fill={fill} transform={"rotate("+120*i+" 24 24)"} d="M1 26C1 14 9 5 20 5c4 0 7-2 9-5 3 8-1 16-8 17C13 15 6 19 1 26Z"/>)}
  </svg>;
}

function SiteHeader() {
  const [panel,setPanel] = useState<"search"|"menu"|null>(null);
  const [cartCount, setCartCount] = useState(() => getCart().length);
  const [user, setUser] = useState<Account | null>(null);
  const [accountMenuOpen, setAccountMenuOpen] = useState(false);
  const [notificationsOpen, setNotificationsOpen] = useState(false);
  const [notifications, setNotifications] = useState<SiteNotification[]>([]);
  const [unreadCount, setUnreadCount] = useState(0);
  const searchQuery = new URLSearchParams(window.location.search).get("q") || "";

  useEffect(() => {
    const refreshCount = () => setCartCount(getCart().length);
    window.addEventListener("cartchange", refreshCount);
    window.addEventListener("storage", refreshCount);
    return () => {
      window.removeEventListener("cartchange", refreshCount);
      window.removeEventListener("storage", refreshCount);
    };
  }, []);

  const loadNotifications = async () => {
    if (!user) return;
    try { const response=await fetch("/api/notifications"); if(!response.ok)return; const data=await response.json() as {items:SiteNotification[];unreadCount:number};setNotifications(data.items);setUnreadCount(data.unreadCount); } catch {}
  };
  useEffect(() => { if (!user) { setNotifications([]); setUnreadCount(0); return; } void loadNotifications(); const timer=window.setInterval(loadNotifications,60000); return ()=>window.clearInterval(timer); }, [user?.id]);
  const openNotification = async (item: SiteNotification) => { if(!item.isRead){await fetch(`/api/notifications/${item.id}/read`,{method:"PATCH"});setNotifications((current)=>current.map(n=>n.id===item.id?{...n,isRead:true}:n));setUnreadCount((current)=>Math.max(0,current-1));} if(item.productSlug)window.location.href="/product/"+encodeURIComponent(item.productSlug);else setNotificationsOpen(false); };
  const readAllNotifications = async () => { await fetch("/api/notifications/read-all",{method:"PATCH"});setNotifications((current)=>current.map(n=>({...n,isRead:true})));setUnreadCount(0); };

  useEffect(() => {
    fetch("/api/auth/me")
      .then((response) => response.ok ? moneyJSON(response) as Promise<{ user: Account }> : null)
      .then((data) => setUser(data?.user ?? null))
      .catch(() => setUser(null));
    const refreshBalance = (event: Event) => {
      const balance = (event as CustomEvent<bigint>).detail;
      setUser((current) => current ? { ...current, balance } : current);
    };
    window.addEventListener("walletchange", refreshBalance);
    return () => window.removeEventListener("walletchange", refreshBalance);
  }, []);

  const signOut = async () => {
    try {
      const response = await fetch("/api/auth/logout", { method: "POST" });
      if (response.ok) setUser(null);
    } catch {}
  };

  return (
    <header className={"site-header " + (panel || "")} onKeyDown={e=>{if(e.key==="Escape")setPanel(null)}}>
      <div className="header-main page-width">
        <button className="mobile-toggle" aria-label="Navigation" aria-expanded={panel==="menu"} onClick={()=>setPanel(panel==="menu"?null:"menu")}><Icon name="menu"/></button>
        <a className="brand" href="/" aria-label="Eneba Marketplace home">
          <BrandMark /> eneba
        </a>
        <HeaderSearch initialQuery={searchQuery} />
        <div className="header-actions">
          <button className="mobile-toggle" aria-label="Search" aria-expanded={panel==="search"} onClick={()=>{setPanel(panel==="search"?null:"search");if(panel!=="search")requestAnimationFrame(()=>document.querySelector<HTMLInputElement>(".search-box input")?.focus())}}><Icon name="search"/></button>
          <LocaleSelector />
          <a href="/wishlist" aria-label="Wishlist" className="icon-button"><Icon name="heart"/></a>
          {user && <div className="notification-wrap"><button type="button" aria-label={`Notifications, ${unreadCount} unread`} aria-expanded={notificationsOpen} className="icon-button notification-trigger" onClick={()=>{setNotificationsOpen((open)=>!open);void loadNotifications();}}><Icon name="bell"/>{unreadCount>0&&<span className="notification-count">{unreadCount}</span>}</button>{notificationsOpen&&<div className="notification-menu"><div className="notification-heading"><strong>Notifications</strong><button type="button" onClick={readAllNotifications} disabled={unreadCount===0}>Mark all read</button></div>{notifications.length===0?<p className="notification-empty">You’re all caught up.</p>:notifications.map(item=><button type="button" className={`notification-item ${item.isRead?"":"unread"}`} key={item.id} onClick={()=>void openNotification(item)}><strong>{item.title}</strong><span>{item.message}</span><small>{new Date(item.createdAt).toLocaleString()}</small></button>)}</div>}</div>}
          <a href="/cart" aria-label={"Shopping cart, " + cartCount + " items"} className="icon-button cart-link"><Icon name="cart"/>{cartCount > 0 && <span className="cart-count">{cartCount}</span>}</a>
          {user
            ? <div className="account-menu-wrap">
                <button type="button" className="account-trigger" aria-expanded={accountMenuOpen} onClick={() => setAccountMenuOpen((open) => !open)} aria-label="Account"><Icon name="user"/></button>
                {accountMenuOpen && <div className="account-menu">
                  <span className="account-menu-label">Signed in as</span>
                  <strong>{user.email}</strong>
                  <span className="account-menu-balance">Balance: {formatPrice(user.balance, "EUR")}</span>
                  <a href="/wishlist">{translate("Wishlist")}</a>
                  <a href="/activity">{translate("Activity")}</a>
                  <a href="/settings">{translate("Settings")}</a>
                  <a href="/wallet">{translate("My wallet")}</a>
                  {(user.role === "key_seller" || user.role === "admin") && <a href="/seller">{translate("Seller dashboard")}</a>}
                  {user.role === "admin" && <a href="/admin">{translate("Admin panel")}</a>}
                  <button type="button" onClick={signOut}>{translate("Sign out")}</button>
                </div>}
              </div>
            : <span className="account-links"><a href="/login" aria-label="Sign in"><Icon name="user"/></a><a href="/login">{translate("Sign in")}</a><span>|</span><a href="/register">{translate("Register")}</a></span>}
        </div>
      </div>
      <nav className="main-nav page-width" aria-label="Main navigation">
        {navigation.map((item) => <a href={item.href} key={item.label}>{item.label==="Categories" && <Icon name="menu"/>}{translate(item.label)}</a>)}
        <a className="giveaway-link" href="/store?category=giveaway">{translate("Giveaway")}</a>
        {["Steam","PlayStation","Xbox","Nintendo"].map(name=><a key={name} href={menuLinks[name]}>{name}</a>)}
      </nav>
    </header>
  );
}

function LocaleSelector() {
  const [preferences, setPreferences] = useState(readLocaleSettings);
  const [open, setOpen] = useState(false);
  useEffect(() => { document.documentElement.lang = preferences.language; }, [preferences.language]);
  const update = (next: LocaleSettings) => {
    setPreferences(next);
    localStorage.setItem(localeStorageKey, JSON.stringify(next));
    document.documentElement.lang = next.language;
    window.dispatchEvent(new Event("localechange"));
  };
  return <div className="locale-wrap">
    <button type="button" className="locale" aria-expanded={open} aria-haspopup="true" onClick={() => setOpen((value) => !value)}>🌐 {preferences.language === "lt" ? "Lietuvių" : "English"} · {preferences.currency}</button>
    {open && <div className="locale-menu">
      <label>{preferences.language === "lt" ? "Kalba" : "Language"}<select value={preferences.language} onChange={(event) => update({ ...preferences, language: event.target.value as SiteLanguage })}><option value="en">English</option><option value="lt">Lietuvių</option></select></label>
      <label>{preferences.language === "lt" ? "Rodymo valiuta" : "Display currency"}<select value={preferences.currency} onChange={(event) => update({ ...preferences, currency: event.target.value as SiteCurrency })}><option value="EUR">EUR · Euro</option><option value="USD">USD · US dollar</option><option value="GBP">GBP · British pound</option></select></label>
      <small>{preferences.language === "lt" ? "Apytiksliai kursai. Atsiskaitymas demonstracinėje versijoje vyksta EUR." : "Approximate display rates. Demo checkout remains in EUR."}</small>
    </div>}
  </div>;
}

function HeaderSearch({ initialQuery }: { initialQuery: string }) {
  const [query, setQuery] = useState(initialQuery);
  const [open, setOpen] = useState(false);
  const [suggestions, setSuggestions] = useState<SearchSuggestions>({ products: [], popular: [] });
  useEffect(() => setQuery(initialQuery), [initialQuery]);
  useEffect(() => {
    if (!open) return;
    const controller = new AbortController();
    const timer = window.setTimeout(() => {
      fetch("/api/search/suggestions?q=" + encodeURIComponent(query.trim()), { signal: controller.signal })
        .then((response) => response.ok ? moneyJSON(response) as Promise<SearchSuggestions> : null)
        .then((data) => { if (data) setSuggestions(data); })
        .catch(() => {});
    }, 140);
    return () => { window.clearTimeout(timer); controller.abort(); };
  }, [open, query]);
  const submit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (query.trim()) window.location.href = "/search?q=" + encodeURIComponent(query.trim());
  };
  const searchPopular = (term: string) => { window.location.href = "/search?q=" + encodeURIComponent(term); };
  return <form className="search-box" action="/search" method="get" role="search" onSubmit={submit} onFocus={() => setOpen(true)} onBlur={(event) => { if (!event.currentTarget.contains(event.relatedTarget as Node | null)) window.setTimeout(() => setOpen(false), 120); }}>
    <Icon name="search"/>
    <input type="search" name="q" value={query} onChange={(event) => setQuery(event.target.value)} placeholder={translate("Search for games, top-ups and more")} aria-label="Search games and gift cards" aria-expanded={open} aria-controls="search-suggestions" autoComplete="off" />
    {open && <div className="search-suggestions" id="search-suggestions" aria-label="Search suggestions">
      {suggestions.products.length > 0 && <div className="search-suggestion-group"><span className="search-suggestion-heading">{translate(query.trim() ? "Matching games" : "Explore games")}</span>{suggestions.products.map((product) => <a className="search-product-suggestion" href={`/product/${encodeURIComponent(product.slug)}`} key={product.slug}><span className={`search-suggestion-cover cover--${product.cover}`} aria-hidden="true"><ProductArtwork url={product.imageUrl} alt="" className="product-artwork"/>✦</span><span><strong>{product.name}</strong><small>{product.platform} · {product.category}</small></span><b>→</b></a>)}</div>}
      {suggestions.popular.length > 0 && <div className="search-suggestion-group"><span className="search-suggestion-heading">{translate("Most searched")}</span>{suggestions.popular.map((term) => <button className="search-term-suggestion" type="button" key={term} onMouseDown={(event) => event.preventDefault()} onClick={() => searchPopular(term)}><span aria-hidden="true">⌕</span>{term}<b>↗</b></button>)}</div>}
      {suggestions.products.length === 0 && suggestions.popular.length === 0 && <p className="search-suggestion-empty">Search by game, platform, or category.</p>}
    </div>}
  </form>;
}

function SiteFooter({ status }: { status: ApiStatus }) {
  const message = status === "online" ? "API connected" : status === "checking" ? "Connecting to API…" : "API unavailable";
  return (
    <footer className="site-footer">
      <div className="page-width footer-content">
        <a className="brand brand--footer" href="/"><BrandMark /> eneba</a>
        <span><a href="/store">Explore games</a></span>
        <span className="footer-status"><i className={"api-dot api-dot--" + status} />{message}</span>
      </div>
    </footer>
  );
}

function HomePage() {
  const [blocks, setBlocks] = useState<HomepageBlock[]>([]);
  const [catalog, setCatalog] = useState<Product[]>([]);
  const [requestStatus, setRequestStatus] = useState<RequestStatus>("loading");

  useEffect(() => {
    fetch("/api/homepage")
      .then((response) => {
        if (!response.ok) throw new Error("Could not load homepage content");
        return moneyJSON(response) as Promise<HomepageBlock[]>;
      })
      .then((data) => {
        setBlocks(data);
        setRequestStatus("ready");
      })
      .catch(() => setRequestStatus("error"));
  }, []);

  useEffect(() => {
    fetch("/api/products")
      .then((response) => response.ok ? moneyJSON(response) as Promise<Product[]> : [])
      .then((data) => setCatalog(data))
      .catch(() => setCatalog([]));
  }, []);

  const featuredProducts = blocks.flatMap((block) => block.products || []).slice(0, 3);
  const sellerMap = new Map<string, TopSeller>();
  for (const product of catalog) {
    for (const offer of product.offers || []) {
      const name = publicSeller(offer.seller);
      const seller = sellerMap.get(name) || { name, offerCount: 0, products: [] };
      seller.offerCount += 1;
      if (!seller.products.some((item) => item.slug === product.slug)) seller.products.push(product);
      sellerMap.set(name, seller);
    }
  }
  const topSellers = [...sellerMap.values()].sort((a, b) => b.offerCount - a.offerCount || a.name.localeCompare(b.name)).slice(0, 3);

  if (requestStatus !== "ready") {
    return (
      <main className="page-width main-content home-page">
        <div className={"catalog-message" + (requestStatus === "error" ? " catalog-message--error" : "")}>
          {requestStatus === "loading" ? "Loading the Eneba marketplace…" : "Homepage content is unavailable. Check that the API is running."}
        </div>
      </main>
    );
  }

  return (
    <main id="home" className="page-width main-content home-page">
      {blocks.map((block) => {
        if (block.kind === "hero") {
          return (
            <section className="hero-banner" id="deals" aria-labelledby="hero-title" key={block.id}>
              <div className="hero-copy">
                {block.imageUrl && <HomepageImage src={block.imageUrl} alt={block.imageAlt || block.title} className="home-banner-image" />}
                <p className="eyebrow">{translate(block.eyebrow)}</p>
                <h1 id="hero-title">{translate(block.title)}<br /><span>{translate(block.accentText)}</span></h1>
                <p className="hero-description">{translate(block.description)}</p>
                <a className="hero-cta" href={block.ctaHref}>{translate(block.ctaLabel)} <span aria-hidden="true">→</span></a>
              </div>
              <div className="home-featured-art" aria-label="Featured games">
                {featuredProducts.map(product => <a href={"/product/"+encodeURIComponent(product.slug)} key={product.slug}>
                    <ProductArtwork url={product.imageUrl} alt={product.name} className="home-feature-image" />
                    <strong>{formatPrice(product.price, product.currency)}</strong>
                  </a>)}
              </div>
            </section>
          );
        }

        if (block.kind === "categories") {
          return (
            <section className="category-rail" aria-label={translate(block.title)} key={block.id}>
              {block.items.map((item) => (
                <a className="category-link" href={item.title === "Games" ? "/store?category=games&platform=PC" : menuLinks[item.title] || item.href} key={item.title}>
                  <span className="category-icon" aria-hidden="true"><Icon name={item.title}/></span>
                  <span>{translate(item.title)}</span>
                </a>
              ))}
            </section>
          );
        }

        if (block.kind === "products") {
          const extra = catalog.filter(p => !block.products.some(item => item.slug === p.slug));
          const row = block.products.concat(extra.slice(0, Math.max(0, 5 - block.products.length)));
          return (
            <section className="product-section home-featured-section" aria-labelledby={block.id + "-title"} key={block.id}>
              <div className="section-heading">
                <div><p className="section-kicker">{translate(block.eyebrow)}</p><h2 id={block.id + "-title"}>{translate(block.title)}</h2></div>
              </div>
              {block.products.length > 0
                ? <div className="home-product-rail">{row.map((product) => <ProductCard key={product.slug} product={product} home />)}</div>
                : <div className="catalog-message">There are no featured products right now.</div>}
              {block.ctaLabel && <a href={block.ctaHref} className="see-all">{translate(block.ctaLabel)}</a>}
            </section>
          );
        }

        if (block.kind === "highlights") return <section className="benefits" key={block.id} aria-label={block.title}>
          {block.items.map(item=><a key={item.title} href={item.href}><strong>{translate(item.title)}</strong>{translate(item.description)}</a>)}
        </section>;
        return null;
      })}
      {topSellers.length > 0 && <section className="product-section home-top-sellers" aria-labelledby="top-sellers-title">
        <div className="section-heading"><div><p className="section-kicker">MARKETPLACE SELLERS</p><h2 id="top-sellers-title">Top sellers</h2></div><span className="home-seller-ranking">Ranked by active offers</span></div>
        <div className="home-seller-grid">{topSellers.map((seller) => <article className="home-seller-card" key={seller.name}>
          <div className="home-seller-avatar" aria-hidden="true">{seller.name.slice(0, 1).toUpperCase()}</div>
          <div className="home-seller-info"><strong>{seller.name}</strong><span>{seller.offerCount} active {seller.offerCount === 1 ? "offer" : "offers"}</span></div>
          {seller.products[0] && <a href={`/product/${encodeURIComponent(seller.products[0].slug)}`}>View offer <span aria-hidden="true">→</span></a>}
        </article>)}</div>
      </section>}
    </main>
  );
}

function StorePage() {
  const params = new URLSearchParams(window.location.search);
  const section = (params.get("category") || "").toLowerCase();
  const [products, setProducts] = useState<Product[]>([]);
  const [requestStatus, setRequestStatus] = useState<RequestStatus>("loading");
  const [platform, setPlatform] = useState(params.get("platform") || "all");
  const [region, setRegion] = useState("all");
  const [platforms, setPlatforms] = useState<string[]>([]);
  const [regions, setRegions] = useState<string[]>([]);
  const [sort, setSort] = useState(params.get("sort") || "recommended");
  const [offset, setOffset] = useState(0);
  const [total, setTotal] = useState(0);

  useEffect(() => {
    fetch("/api/products/filters").then(response => response.ok ? response.json() as Promise<{ platforms: string[]; regions: string[] }> : null).then(filters => {
      if (filters) { setPlatforms(filters.platforms); setRegions(filters.regions); }
    }).catch(() => {});
  }, []);

  useEffect(() => {
    const controller = new AbortController();
    const request = new URLSearchParams({ limit: "24", offset: String(offset), sort });
    if (section) request.set("category", section);
    if (platform !== "all") request.set("platform", platform);
    if (region !== "all") request.set("region", region);
    fetch("/api/products?" + request, { signal: controller.signal })
      .then((response) => {
        if (!response.ok) throw new Error("Could not load products");
        setTotal(Number(response.headers.get("X-Total-Count") || 0));
        return moneyJSON(response) as Promise<Product[]>;
      })
      .then((data) => {
        setProducts(data);
        setRequestStatus("ready");
      })
      .catch(() => { if (!controller.signal.aborted) setRequestStatus("error"); });
    return () => controller.abort();
  }, [section, platform, region, sort, offset]);

  const sectionDetails: Record<string, { title: string; caption: string; heading: string }> = {
    games: { title: "Games", caption: "Browse digital game keys across the platforms in our sample catalog.", heading: "Games" },
    software: { title: "Software", caption: "Software listings will appear here when they are added to the catalog.", heading: "Software" },
    "gift-cards": { title: "Gift cards", caption: "Gift card listings will appear here when they are added to the catalog.", heading: "Gift cards" },
    "top-ups": { title: "Top-ups", caption: "Top-up listings will appear here when they are added to the catalog.", heading: "Top-ups" },
    giveaway: { title: "Giveaway", caption: "Giveaway offers will appear here when a promotion is active.", heading: "Giveaway offers" },
  };
  const currentSection = sectionDetails[section];
  const visibleProducts = products;

  return (
    <main className="page-width inner-page">
      <div className="breadcrumbs"><a href="/">Home</a><span>›</span><span>{currentSection?.title || "Store"}</span></div>
      <div className="page-title-row">
        <div><p className="section-kicker">{translate("THE MARKETPLACE")}</p><h1 className="page-title">{translate(currentSection?.title || (sort === "price-low" ? "Cheap games" : "Explore games"))}</h1><p className="page-subtitle">{translate(currentSection?.caption || "Compare game keys by platform, region and price.")}</p></div>
        <span className="result-count">{requestStatus === "ready" ? total + (total===1?" product":" products") : ""}</span>
      </div>

      <div className="store-layout">
        <aside className="filter-panel" aria-label="Product filters">
          <h2>{translate("Filters")}</h2>
          <label className="filter-field">{translate("Platform")}
            <select value={platform} onChange={(event) => { setOffset(0); setPlatform(event.target.value); }}>
              <option value="all">All platforms</option>
              {platforms.map((item) => <option key={item} value={item}>{item}</option>)}
            </select>
          </label>
          <label className="filter-field">{translate("Region")}
            <select value={region} onChange={(event) => { setOffset(0); setRegion(event.target.value); }}>
              <option value="all">All regions</option>
              {regions.map((item) => <option key={item} value={item}>{item}</option>)}
            </select>
          </label>
        </aside>

        <section className="store-results" aria-labelledby="store-results-title">
          <div className="results-toolbar">
            <h2 id="store-results-title">{currentSection?.heading || (sort === "price-low" ? "Cheapest games" : "All games")}</h2>
            <label className="sort-field">{translate("Sort by")}
              <select value={sort} onChange={(event) => { setOffset(0); setSort(event.target.value); }}>
                <option value="recommended">{translate("Recommended")}</option>
                <option value="price-low">{translate("Price: low to high")}</option>
                <option value="price-high">{translate("Price: high to low")}</option>
                <option value="name">{translate("Name")}</option>
              </select>
            </label>
          </div>
          {requestStatus === "loading" && <div className="catalog-message">Loading sample products…</div>}
          {requestStatus === "error" && <div className="catalog-message catalog-message--error">The store is temporarily unavailable. Please try again.</div>}
          {requestStatus === "ready" && visibleProducts.length === 0 && <div className="catalog-message"><strong>{currentSection ? translate(`No ${currentSection.title.toLowerCase()} available yet.`) : translate("No products match these filters.")}</strong>{currentSection && <><p>{translate(currentSection.caption)}</p><a href="/store?category=games">{translate("Browse games")} →</a></>}</div>}
          {requestStatus === "ready" && visibleProducts.length > 0 && (
            <div className="store-grid">
              {visibleProducts.map((product) => <ProductCard key={product.slug} product={product} />)}
            </div>
          )}
          {requestStatus === "ready" && total > 24 && <div className="catalog-pagination"><button type="button" disabled={offset === 0} onClick={() => setOffset(Math.max(0, offset - 24))}>Previous</button><span>{Math.floor(offset / 24) + 1} / {Math.ceil(total / 24)}</span><button type="button" disabled={offset + 24 >= total} onClick={() => setOffset(offset + 24)}>Next</button></div>}
        </section>
      </div>
    </main>
  );
}

function ProductCard({ product, home = false }: { product: Product; home?: boolean }) {
  return (
    <article className={"product-card" + (home ? " home-product-card" : "")}>
      <a className="product-card-link" href={"/product/" + encodeURIComponent(product.slug)}>
        <div className={"product-cover cover--" + product.cover}>
          <ProductArtwork url={product.imageUrl} alt={`${product.name} cover art`} className="product-artwork" />
          <span className="product-cover-footer"><Icon name="Games"/>{product.platform}</span>
        </div>
        <div className="product-card-details">
          <strong>{product.name} · {product.platform}</strong>
          <span className="product-meta">{product.region}</span>
          <span className="product-price"><small>From</small> {formatPrice(product.price, product.currency)}</span>
          {!!product.offers?.length && <small className="card-offers">{product.offers.length} {product.offers.length===1?"offer":"offers"}</small>}
        </div>
      </a>
      <WishlistButton productSlug={product.slug} />
    </article>
  );
}

function HomepageImage({ src, alt, className }: { src?: string; alt: string; className: string }) {
  const [failed, setFailed] = useState(!src);
  return <div className={`home-image-slot ${className}`} role="img" aria-label={`${alt} image`}>
    {!failed && src ? <img src={src} alt={alt} loading="lazy" onError={() => setFailed(true)} /> : <span aria-hidden="true">Artwork unavailable</span>}
  </div>;
}

function ProductArtwork({ url, alt, className }: { url?: string; alt: string; className: string }) {
  const [failed, setFailed] = useState(false);
  const [original,setOriginal] = useState(false);
  if (!url || failed) return null;
  const src = !original && url.startsWith("/images/products/") ? url.replace(/\.svg$/, ".jpg") : url;
  return <img className={className} src={src} alt={alt} loading="lazy" decoding="async" onError={() => src===url ? setFailed(true) : setOriginal(true)} />;
}

function WishlistButton({productSlug}:{productSlug:string}) {
  const [notice,setNotice]=useState("");
  const [saving,setSaving]=useState(false);
  const add=async()=>{setSaving(true);setNotice("");try{const response=await fetch("/api/wishlist/items",{method:"POST",headers:{"Content-Type":"application/json"},body:JSON.stringify({productSlug})});if(response.status===401){window.location.href="/login?returnTo="+encodeURIComponent(window.location.pathname+window.location.search);return;}const result=await response.json() as {error?:string};if(response.status===409){setNotice("Saved");return;}if(!response.ok)throw new Error(result.error||"Could not save product");setNotice("Saved");}catch(reason){setNotice(reason instanceof Error?reason.message:"Could not save product");}finally{setSaving(false);}};
  return <div className="wishlist-add-wrap"><button className="wishlist-add" type="button" disabled={saving} onClick={()=>void add()} aria-label="Add to wishlist">{saving?"Saving…":<><Icon name="heart"/><span>Save to wishlist</span></>}</button>{notice&&<span role="status">{notice}</span>}</div>;
}

function WishlistPage() {
  const [items,setItems]=useState<WishlistItem[]>([]);const [status,setStatus]=useState<RequestStatus>("loading");const [error,setError]=useState("");const [notice,setNotice]=useState("");const [query,setQuery]=useState("");const [sort,setSort]=useState("added");const [mode,setMode]=useState("grid");
  const load=async()=>{try{const response=await fetch("/api/wishlist");const data=await moneyJSON(response);if(!response.ok)throw new Error(data.error||"Sign in to view your wishlist.");setItems(data as WishlistItem[]);setStatus("ready");}catch(reason){setError(reason instanceof Error?reason.message:"Could not load wishlist");setStatus("error");}};
  useEffect(()=>{void load();},[]);
  const remove=async(id:number)=>{try{const response=await fetch(`/api/wishlist/items/${id}`,{method:"DELETE"});const data=await response.json();if(!response.ok)throw new Error(data.error||"Could not remove item");setItems(current=>current.filter(item=>item.id!==id));setNotice("Removed from your wishlist.");}catch(reason){setError(reason instanceof Error?reason.message:"Could not remove item");}};
  const moveToCart=(item:WishlistItem)=>{const offer=item.offers[0];if(!offer){setNotice("This product is currently unavailable.");return;}const cart=getCart();if(!cart.some(line=>line.productSlug===item.slug&&line.offerId===offer.id)){saveCart([...cart,{productSlug:item.slug,offerId:offer.id}]);}setNotice(item.name+" added to your cart.");};
  const priceDrops=items.filter(item=>item.previousPrice!==null&&item.price<item.previousPrice).length;
  const savings=items.reduce((sum,item)=>sum+(item.previousPrice!==null&&item.price<item.previousPrice?item.previousPrice-item.price:0n),0n);
  const visible=[...items].filter(item=>item.name.toLowerCase().includes(query.toLowerCase())||item.platform.toLowerCase().includes(query.toLowerCase())).sort((a,b)=>sort==="price"?compareCents(a.price,b.price):sort==="discount"?biggestDiscountFirst(a,b):new Date(b.addedAt).getTime()-new Date(a.addedAt).getTime());
  return <main className="page-width inner-page wishlist-page"><div className="breadcrumbs"><a href="/">Home</a><span>›</span><span>Wishlist</span></div><p className="section-kicker">YOUR SAVED GAMES</p><div className="wishlist-title-row"><div><h1 className="page-title">Wishlist</h1><p className="page-subtitle">Track prices and keep your next games close.</p></div><div className="wishlist-view-toggle"><button className={mode==="grid"?"selected":""} onClick={()=>setMode("grid")}>Grid</button><button className={mode==="list"?"selected":""} onClick={()=>setMode("list")}>List</button></div></div>
    {status==="loading"&&<div className="catalog-message">Loading your wishlist…</div>}
    {status==="error"&&<section className="auth-required"><p className="page-subtitle">{error}</p><a className="hero-cta" href="/login?returnTo=%2Fwishlist">Sign in <span>→</span></a></section>}
    {status==="ready"&&<><div className="wishlist-stats"><article><small>Saved games</small><strong>{items.length}</strong></article><article><small>Price drops</small><strong>{priceDrops}</strong></article><article><small>Potential savings</small><strong>{formatPrice(savings,"EUR")}</strong></article><article><small>Unavailable</small><strong>{items.filter(item=>!item.available).length}</strong></article></div>
      <div className="wishlist-toolbar"><input aria-label="Search wishlist" placeholder="Search saved games" value={query} onChange={event=>setQuery(event.target.value)}/><label>Sort by<select value={sort} onChange={event=>setSort(event.target.value)}><option value="added">Recently added</option><option value="price">Price: low to high</option><option value="discount">Biggest price drops</option></select></label></div>
      {notice&&<p className="seller-notice" role="status">{notice}</p>}{error&&<p className="checkout-error" role="alert">{error}</p>}
      {items.length===0?<div className="wishlist-empty"><span>♡</span><h2>Your wishlist is waiting</h2><p>Save a game to keep an eye on its price.</p><a className="hero-cta" href="/store">Browse games <span>→</span></a></div>:visible.length===0?<div className="catalog-message">No saved games match your search.</div>:<div className={`wishlist-grid ${mode==="list"?"list-view":""}`}>{visible.map(item=><WishlistCard key={item.id} item={item} onRemove={()=>void remove(item.id)} onAddToCart={()=>moveToCart(item)}/>)}</div>}
    </>}
  </main>;
}

function WishlistCard({item,onRemove,onAddToCart}:{item:WishlistItem;onRemove:()=>void;onAddToCart:()=>void}){
  const [target,setTarget]=useState(item.targetPrice?decimal(item.targetPrice):"");const [dropAlert,setDropAlert]=useState(item.notifyOnPriceDrop);const [stockAlert,setStockAlert]=useState(item.notifyOnAvailability);const [saved,setSaved]=useState(false);const [period,setPeriod]=useState("30d");const [history,setHistory]=useState(item.history);
  const update=async(nextTarget=target,nextDrop=dropAlert,nextStock=stockAlert)=>{const response=await fetch(`/api/wishlist/items/${item.id}`,{method:"PATCH",headers:{"Content-Type":"application/json"},body:JSON.stringify({targetPrice:nextTarget||"0",notifyOnPriceDrop:nextDrop,notifyOnAvailability:nextStock})});if(response.ok){setSaved(true);window.setTimeout(()=>setSaved(false),1800);}else{setSaved(false);}};
  const changePeriod=async(value:string)=>{setPeriod(value);try{const response=await fetch(`/api/products/${encodeURIComponent(item.slug)}/price-history?period=${value}`);if(response.ok)setHistory(await moneyJSON(response) as typeof history);}catch{}}
  const {min,max}=bounds(history.map(p=>p.price));
  const chartPoints=history.length>1?history.map((point,index)=>`${index*280/(history.length-1)},${70n-roundedRatio(point.price-min,58n,max-min||1n)}`).join(" "):"";
  return <article className="wishlist-card"><div className={`wishlist-cover cover--${item.cover}`}><ProductArtwork url={item.imageUrl} alt="" className="product-artwork"/><span>{item.platform}</span><strong>{item.name}</strong><a href={`/product/${encodeURIComponent(item.slug)}`}>View product →</a></div><div className="wishlist-card-main"><div className="wishlist-product-heading"><div><a href={`/product/${encodeURIComponent(item.slug)}`}><h2>{item.name}</h2></a><span>{item.platform} · {item.region}</span></div>{!item.available&&<span className="wishlist-unavailable">Unavailable</span>}</div><div className="wishlist-price-row"><strong>{formatPrice(item.price,item.currency)}</strong>{item.previousPrice!==null&&item.previousPrice>0n&&item.previousPrice!==item.price&&<span className={item.price<item.previousPrice?"price-drop":"price-rise"}>{item.price<item.previousPrice?"↓":"↑"} {roundedRatio(item.price>item.previousPrice?item.price-item.previousPrice:item.previousPrice-item.price,100n,item.previousPrice).toString()}%</span>}</div><div className="wishlist-chart"><div className="wishlist-chart-heading"><span>Recorded price history</span><select aria-label={`History period for ${item.name}`} value={period} onChange={event=>void changePeriod(event.target.value)}><option value="7d">7 days</option><option value="30d">30 days</option><option value="90d">90 days</option><option value="all">All history</option></select></div>{history.length>1?<svg viewBox="0 0 280 76" preserveAspectRatio="none" role="img" aria-label={`${history.length} recorded price changes`}>{chartPoints&&<polyline points={chartPoints} fill="none" stroke="#d3ff23" strokeWidth="3" strokeLinejoin="round"/>}</svg>:<p>Price tracking starts with the first recorded change.</p>}</div><div className="wishlist-price-stats"><span>Lowest <b>{item.lowestPrice===null?"—":formatPrice(item.lowestPrice,item.currency)}</b></span><span>Average <b>{item.averagePrice===null?"—":formatPrice(item.averagePrice,item.currency)}</b></span><span>Highest <b>{item.highestPrice===null?"—":formatPrice(item.highestPrice,item.currency)}</b></span></div><div className="wishlist-alerts"><label>Notify below <span><input aria-label={`Target price for ${item.name}`} type="number" min="0" step="0.01" value={target} onChange={event=>setTarget(event.target.value)} placeholder="No target"/><button type="button" onClick={()=>void update()}>Set</button></span></label><label><input type="checkbox" checked={dropAlert} onChange={event=>{setDropAlert(event.target.checked);void update(target,event.target.checked,stockAlert);}}/> Price drops</label><label><input type="checkbox" checked={stockAlert} onChange={event=>{setStockAlert(event.target.checked);void update(target,dropAlert,event.target.checked);}}/> Back in stock</label>{saved&&<small>Alert settings saved</small>}</div><div className="wishlist-actions"><button className="checkout-button" disabled={!item.available} onClick={onAddToCart}>{item.available?"Add to cart":"Unavailable"}</button><button className="report-cancel" onClick={onRemove}>Remove</button><small>Added {new Date(item.addedAt).toLocaleDateString()}</small></div></div></article>;
}

function AccountPage({ register }: { register: boolean }) {
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [error, setError] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const params = new URLSearchParams(window.location.search);
  const requestedPath = params.get("returnTo") || "/store";
  const returnTo = localReturnPath(requestedPath, window.location.origin);
  const returnParam = encodeURIComponent(returnTo);

  const submitCredentials = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setError("");
    setSubmitting(true);
    try {
      const response = await fetch(register ? "/api/auth/register" : "/api/auth/login", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ email, password }),
      });
      const result = await response.json();
      if (!response.ok) throw new Error(result.error || "Could not sign in");
      window.location.assign(returnTo);
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : "Could not sign in");
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <main className="page-width inner-page auth-page">
      <div className="breadcrumbs"><a href="/">Home</a><span>›</span><span>{register ? "Register" : "Log in"}</span></div>
      <section className="auth-panel">
        <p className="section-kicker">YOUR ENEBA ACCOUNT</p>
        <h1 className="page-title">{register ? "Create your account" : "Welcome back"}</h1>
        <p className="page-subtitle">{register ? "Register to save your account and continue to checkout." : "Sign in to continue to checkout."}</p>
        <form className="auth-form" onSubmit={submitCredentials}>
          <label className="checkout-field">Email
            <input type="email" autoComplete="email" required maxLength={254} value={email} onChange={(event) => setEmail(event.target.value)} />
          </label>
          <label className="checkout-field">Password
            <input type="password" autoComplete={register ? "new-password" : "current-password"} required minLength={register ? 8 : undefined} maxLength={72} value={password} onChange={(event) => setPassword(event.target.value)} />
          </label>
          {register && <p className="demo-caption">Use at least 8 characters. Passwords are stored as secure hashes.</p>}
          {error && <p className="checkout-error" role="alert">{error}</p>}
          <button type="submit" className="checkout-button" disabled={submitting}>{submitting ? "Please wait…" : register ? "Create account" : "Sign in"}</button>
        </form>
        <p className="auth-switch">
          {register ? "Already have an account?" : "New to Eneba?"}{" "}
          <a href={register ? "/login?returnTo=" + returnParam : "/register?returnTo=" + returnParam}>
            {register ? "Sign in" : "Create an account"}
          </a>
        </p>
      </section>
    </main>
  );
}

function SellerPage() {
  const [displayName, setDisplayName] = useState("");
  const [savedName, setSavedName] = useState("");
  const [savingName, setSavingName] = useState(false);
  const [products, setProducts] = useState<Product[]>([]);
  const [listings, setListings] = useState<SellerListing[]>([]);
  const [sales, setSales] = useState<SellerSale[]>([]);
  const [productSlug, setProductSlug] = useState("");
  const [region, setRegion] = useState("Global");
  const [price, setPrice] = useState("");
  const [keyCodes, setKeyCodes] = useState("");
  const [status, setStatus] = useState<RequestStatus>("loading");
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const [busyListing, setBusyListing] = useState("");

  const loadSellerPage = async () => {
    const [profileResponse, productsResponse, listingsResponse, salesResponse] = await Promise.all([
      fetch("/api/seller/profile"), fetch("/api/products"), fetch("/api/seller/listings"), fetch("/api/seller/sales"),
    ]);
    if (profileResponse.status === 401) throw new Error("Sign in to open your seller dashboard.");
    if (!profileResponse.ok) throw new Error("Could not load your seller profile. A seller account is required.");
    const profile = await profileResponse.json() as { displayName: string };
    setDisplayName(profile.displayName);
    setSavedName(profile.displayName);
    if (!productsResponse.ok || !listingsResponse.ok || !salesResponse.ok) {
      const result = await (listingsResponse.ok ? salesResponse : listingsResponse).json().catch(() => ({})) as { error?: string };
      throw new Error(result.error || "Could not load your seller listings.");
    }
    const [catalog, sellerListings, sellerSales] = await Promise.all([
      moneyJSON(productsResponse) as Promise<Product[]>, moneyJSON(listingsResponse) as Promise<SellerListing[]>, moneyJSON(salesResponse) as Promise<SellerSale[]>,
    ]);
    setProducts(catalog);
    setListings(sellerListings);
    setSales(sellerSales);
    setProductSlug((current) => current || catalog[0]?.slug || "");
    setStatus("ready");
  };

  const saveProfile = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setSavingName(true);
    setNotice("");
    setError("");
    try {
      const response = await fetch("/api/seller/profile", {
        method: "PATCH", headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ displayName }),
      });
      const result = await response.json();
      if (!response.ok) throw new Error(result.error || "Could not save your public name.");
      setSavedName(result.displayName);
      setNotice("Public seller name updated.");
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : "Could not save your public name.");
    } finally {
      setSavingName(false);
    }
  };

  const updateListing = async (listing: SellerListing, price: string) => {
    setError(""); setNotice(""); setBusyListing(listing.id);
    try {
      const response = await fetch(`/api/seller/listings/${encodeURIComponent(listing.id)}`, { method: "PATCH", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ price }) });
      const result = await response.json() as { error?: string };
      if (!response.ok) throw new Error(result.error || "Could not update listing.");
      setNotice("Listing price updated."); await loadSellerPage();
    } catch (reason) { setError(reason instanceof Error ? reason.message : "Could not update listing."); }
    finally { setBusyListing(""); }
  };

  const removeListing = async (listing: SellerListing) => {
    if (!window.confirm(`Remove your ${listing.product} listing? Its unsold keys will be deleted.`)) return;
    setError(""); setNotice(""); setBusyListing(listing.id);
    try {
      const response = await fetch(`/api/seller/listings/${encodeURIComponent(listing.id)}`, { method: "DELETE" });
      const result = await response.json() as { error?: string };
      if (!response.ok) throw new Error(result.error || "Could not remove listing.");
      setNotice("Listing removed."); await loadSellerPage();
    } catch (reason) { setError(reason instanceof Error ? reason.message : "Could not remove listing."); }
    finally { setBusyListing(""); }
  };

  useEffect(() => {
    loadSellerPage().catch((reason: unknown) => {
      setError(reason instanceof Error ? reason.message : "Could not load seller dashboard.");
      setStatus("error");
    });
  }, []);

  const submitListing = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setError("");
    setNotice("");
    setSubmitting(true);
    try {
      const response = await fetch("/api/seller/listings", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ productSlug, region, price, keyCodes }),
      });
      const result = await moneyJSON(response) as SellerListing & { error?: string };
      if (!response.ok) throw new Error(result.error || "Could not save your listing.");
      setPrice("");
      setKeyCodes("");
      setNotice("Your listing was saved and is now available on its product page.");
      await loadSellerPage();
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : "Could not save your listing.");
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <main className="page-width inner-page seller-page">
      <div className="breadcrumbs"><a href="/">Home</a><span>›</span><span>Seller dashboard</span></div>
      <div className="page-title-row"><div><p className="section-kicker">KEY SELLER AREA</p><h1 className="page-title">Seller dashboard</h1><p className="page-subtitle">Create a listing for a game already in the catalog.</p></div></div>
      {status === "loading" && <div className="catalog-message">Loading your seller dashboard…</div>}
      {status === "error" && <div className="catalog-message catalog-message--error">{error}</div>}
      {status === "ready" && <>
      <section className="seller-stats"><div><span>Sales</span><strong>{sales.length}</strong></div><div><span>Sales total</span><strong>{formatPrice(sales.reduce((sum, sale) => sum + sale.price, 0n), "EUR")}</strong></div><div><span>Active listings</span><strong>{listings.length}</strong></div></section>
      {notice && <p className="seller-notice" role="status">{notice}</p>}{error && <p className="checkout-error" role="alert">{error}</p>}
      <form className="seller-form" onSubmit={saveProfile}>
        <label className="checkout-field">Public seller name
          <input required minLength={3} maxLength={32} value={displayName} disabled={savingName}
            autoComplete="off" onChange={event => setDisplayName(event.target.value)} />
        </label>
        <p className="demo-caption">Shown on offers and new orders. Use a shop name without personal details. Use 3–32 English letters or digits with internal spaces, hyphens or underscores.</p>
        <button className="secondary-button" disabled={savingName || displayName === savedName}>{savingName ? "Saving…" : "Save public name"}</button>
      </form>
      <div className="seller-layout">
        <form className="seller-form" onSubmit={submitListing}>
          <h2>Post a key for sale</h2>
          <label className="checkout-field">Game
            <select required value={productSlug} onChange={(event) => setProductSlug(event.target.value)}>
              {products.map((product) => <option key={product.slug} value={product.slug}>{product.name} · {product.platform}</option>)}
            </select>
          </label>
          <label className="checkout-field">Region
            <select value={region} onChange={(event) => setRegion(event.target.value)}><option>Global</option><option>EU</option><option>US</option><option>UK</option><option>Other</option></select>
          </label>
          <label className="checkout-field">Price (EUR)
            <input type="number" min="0.01" max="99999" step="0.01" required value={price} onChange={(event) => setPrice(event.target.value)} />
          </label>
          <label className="checkout-field">Game key
            <textarea required maxLength={500000} value={keyCodes} onChange={(event) => setKeyCodes(event.target.value)} placeholder="Paste one key per line" />
          </label>
          <p className="demo-caption">Add one key per line. Each purchase uses one key; available quantity is tracked automatically. Keys stay private.</p>
          <button type="submit" className="checkout-button" disabled={submitting}>{submitting ? "Saving listing…" : "Publish listing"}</button>
        </form>
        <section className="seller-listings">
          <h2>Your listings <span>{listings.length}</span></h2>
          {listings.length === 0
            ? <p className="demo-caption">You haven’t posted a listing yet.</p>
            : <div className="seller-listing-list">{listings.map((listing) => <SellerListingRow key={listing.id} listing={listing} busy={busyListing === listing.id} onSave={updateListing} onRemove={removeListing} />
              )}</div>}
        </section>
      </div>
      <section className="seller-sales">
        <h2>Recent sales <span>{sales.length}</span></h2>
        {sales.length === 0 ? <p className="demo-caption">Your completed sales will appear here.</p> : <div className="seller-sale-list">{sales.map((sale, index) => <article className="seller-sale" key={`${sale.orderId}-${index}`}>
          <div><strong>{sale.product}</strong><span>{sale.platform} · {sale.region} · {new Date(sale.soldAt).toLocaleString()}</span></div><span>Order {sale.orderId}</span><strong>{formatPrice(sale.price, sale.currency)}</strong>
        </article>)}</div>}
      </section>
      </>}
    </main>
  );
}

function SellerListingRow({ listing, busy, onSave, onRemove }: { listing: SellerListing; busy: boolean; onSave: (listing: SellerListing, price: string) => void; onRemove: (listing: SellerListing) => void }) {
  const [price, setPrice] = useState(decimal(listing.price));
  useEffect(() => setPrice(decimal(listing.price)), [listing.price]);
  return <article className="seller-listing" key={listing.id}>
    <div><strong>{listing.product}</strong><span>{listing.platform} · {listing.region} · {listing.quantity} available</span></div>
    <label className="seller-price-edit">Price (EUR)<input type="number" min="0.01" max="99999" step="0.01" value={price} onChange={(event) => setPrice(event.target.value)} /></label>
    <button className="secondary-button seller-action" type="button" disabled={busy || (cents(price) ?? 0n) <= 0n} onClick={() => onSave(listing, price)}>Save</button>
    <button className="seller-remove" type="button" disabled={busy} onClick={() => onRemove(listing)}>Remove</button>
  </article>;
}

function WalletPage() {
  const [wallet, setWallet] = useState<{ balance: bigint; transactions: WalletTransaction[] } | null>(null);
  const [amount, setAmount] = useState("25");
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [loading, setLoading] = useState(true);
  const [submitting, setSubmitting] = useState(false);
  const enteredAmount = cents(amount) ?? 0n;
  const bonusPreview = roundedRatio(enteredAmount, 1n, 5n);
  const totalCreditPreview = enteredAmount + bonusPreview;

  const loadWallet = async () => {
    const response = await fetch("/api/wallet");
    const result = await moneyJSON(response) as { balance?: bigint; transactions?: WalletTransaction[]; error?: string };
    if (!response.ok) throw new Error(result.error || "Sign in to view your wallet.");
    setWallet({ balance: result.balance ?? 0n, transactions: result.transactions ?? [] });
    window.dispatchEvent(new CustomEvent("walletchange", { detail: result.balance ?? 0n }));
  };

  useEffect(() => {
    loadWallet().catch((reason: unknown) => setError(reason instanceof Error ? reason.message : "Could not load wallet."))
      .finally(() => setLoading(false));
  }, []);

  const addBalance = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setError("");
    setNotice("");
    setSubmitting(true);
    try {
      const response = await fetch("/api/wallet/deposit", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ amount }),
      });
      const result = await moneyJSON(response) as { balance?: bigint; deposit?: bigint; bonus?: bigint; credited?: bigint; error?: string };
      if (!response.ok) throw new Error(result.error || "Could not add balance.");
      setNotice(`${formatPrice(result.deposit ?? enteredAmount, "EUR")} top-up + ${formatPrice(result.bonus ?? 0n, "EUR")} bonus = ${formatPrice(result.credited ?? totalCreditPreview, "EUR")} added to your demo wallet.`);
      await loadWallet();
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : "Could not add balance.");
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <main className="page-width inner-page wallet-page">
      <div className="breadcrumbs"><a href="/">Home</a><span>›</span><span>My wallet</span></div>
      <p className="section-kicker">YOUR ACCOUNT</p>
      <h1 className="page-title">My wallet</h1>
      {loading && <div className="catalog-message">Loading your balance…</div>}
      {!loading && !wallet && <section className="auth-required"><p className="page-subtitle">{error || "Sign in to use your wallet."}</p><a className="hero-cta" href="/login?returnTo=%2Fwallet">Sign in <span aria-hidden="true">→</span></a></section>}
      {!loading && wallet && <div className="wallet-layout">
        <section className="wallet-card">
          <span>Available balance</span>
          <strong>{formatPrice(wallet.balance, "EUR")}</strong>
          <p>Demo funds for this marketplace preview.</p>
        </section>
        <form className="wallet-add-form" onSubmit={addBalance}>
          <div className="wallet-promo-banner"><span>WALLET BONUS</span><strong>Get 20% extra</strong><small>on every top-up</small></div>
          <h2>Top up your wallet</h2>
          <p className="demo-caption">Add €5–€500 in simulated funds and receive a 20% demo bonus. No payment is processed.</p>
          <label className="checkout-field">Amount (EUR)
            <input type="number" min="5" max="500" step="0.01" required value={amount} onChange={(event) => setAmount(event.target.value)} />
          </label>
          <div className="wallet-amount-presets" aria-label="Choose a top-up amount">{[10, 25, 50, 100].map((value) => <button type="button" className={enteredAmount === BigInt(value) * 100n ? "selected" : ""} key={value} onClick={() => setAmount(String(value))}>€{value}</button>)}</div>
          <div className="wallet-bonus-preview"><span>Your top-up <strong>{formatPrice(enteredAmount, "EUR")}</strong></span><span>20% bonus <strong>+{formatPrice(bonusPreview, "EUR")}</strong></span><span className="wallet-bonus-total">Total added <strong>{formatPrice(totalCreditPreview, "EUR")}</strong></span></div>
          {notice && <p className="seller-notice" role="status">{notice}</p>}
          {error && <p className="checkout-error" role="alert">{error}</p>}
          <button type="submit" className="checkout-button" disabled={submitting || enteredAmount < 500n || enteredAmount > 50000n}>{submitting ? "Adding balance…" : `Add ${formatPrice(totalCreditPreview, "EUR")} to wallet`}</button>
        </form>
        <section className="wallet-history">
          <h2>Recent activity</h2>
          {wallet.transactions.length === 0
            ? <p className="demo-caption">Your wallet activity will appear here.</p>
            : wallet.transactions.map((transaction, index) => <article className="wallet-transaction" key={transaction.createdAt + index}>
                <span><strong>{transaction.kind === "demo_deposit" ? "Demo top-up" : transaction.kind === "top_up_bonus" ? "20% top-up bonus" : transaction.kind === "sale" ? "Seller earnings" : transaction.kind === "sale_reversal" ? "Reversed seller earnings" : transaction.kind === "refund" ? "Refund" : "Purchase"}</strong><small>{new Date(transaction.createdAt).toLocaleString()}</small></span>
                <strong className={transaction.kind === "purchase" || transaction.kind === "sale_reversal" ? "wallet-debit" : "wallet-credit"}>{transaction.kind === "purchase" || transaction.kind === "sale_reversal" ? "−" : "+"}{formatPrice(transaction.amount, "EUR")}</strong>
              </article>)}
        </section>
      </div>}
    </main>
  );
}

function ActivityPage() {
  const [orders, setOrders] = useState<ActivityOrder[]>([]);
  const [orderKeys, setOrderKeys] = useState<Record<string, RetrievedOrderKey[]>>({});
  const [visibleKeysOrder, setVisibleKeysOrder] = useState<string | null>(null);
  const [loadingKeysOrder, setLoadingKeysOrder] = useState<string | null>(null);
  const [status, setStatus] = useState<RequestStatus>("loading");
  const [error, setError] = useState("");
  const [reportItem, setReportItem] = useState<number | null>(null);
  const [issueType, setIssueType] = useState("key_not_working");
  const [message, setMessage] = useState("");
  const [reportNotice, setReportNotice] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const [refundOrder, setRefundOrder] = useState<string | null>(null);
  const [refundReason, setRefundReason] = useState("");

  const loadActivity = async () => {
    const response = await fetch("/api/account/activity");
    const result = await moneyJSON(response) as ActivityOrder[] | { error?: string };
    if (!response.ok) throw new Error((result as { error?: string }).error || "Could not load your activity.");
    setOrders(result as ActivityOrder[]);
    setStatus("ready");
  };

  useEffect(() => {
    loadActivity().catch((reason: unknown) => {
      setError(reason instanceof Error ? reason.message : "Could not load your activity.");
      setStatus("error");
    });
  }, []);

  const toggleOrderKeys = async (orderId: string) => {
    setError("");
    if (visibleKeysOrder === orderId) {
      setVisibleKeysOrder(null);
      return;
    }
    if (orderKeys[orderId]) {
      setVisibleKeysOrder(orderId);
      return;
    }
    setLoadingKeysOrder(orderId);
    try {
      const response = await fetch(`/api/account/orders/${encodeURIComponent(orderId)}`);
      const result = await moneyJSON(response) as { items?: RetrievedOrderKey[]; error?: string };
      if (!response.ok) throw new Error(result.error || "Could not load purchased keys.");
      setOrderKeys(current => ({ ...current, [orderId]: result.items || [] }));
      setVisibleKeysOrder(orderId);
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : "Could not load purchased keys.");
    } finally {
      setLoadingKeysOrder(null);
    }
  };

  const submitReport = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (reportItem === null) return;
    setError("");
    setReportNotice("");
    setSubmitting(true);
    try {
      const response = await fetch("/api/account/reports", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ itemId: reportItem, issueType, message }),
      });
      const result = await response.json() as { error?: string };
      if (!response.ok) throw new Error(result.error || "Could not send your report.");
      setMessage("");
      setReportItem(null);
      setReportNotice("Your issue report was saved for review.");
      await loadActivity();
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : "Could not send your report.");
    } finally {
      setSubmitting(false);
    }
  };

  const submitRefund = async (event: FormEvent<HTMLFormElement>, orderId: string) => {
    event.preventDefault(); setError(""); setReportNotice(""); setSubmitting(true);
    try {
      const response = await fetch("/api/account/refunds", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ orderId, reason: refundReason }) });
      const result = await response.json() as { error?: string };
      if (!response.ok) throw new Error(result.error || "Could not request a refund.");
      setRefundOrder(null); setRefundReason(""); setReportNotice("Refund request submitted. You can follow up using order " + orderId + ".");
    } catch (reason) { setError(reason instanceof Error ? reason.message : "Could not request a refund."); }
    finally { setSubmitting(false); }
  };

  return (
    <main className="page-width inner-page account-page">
      <div className="breadcrumbs"><a href="/">Home</a><span>›</span><span>Activity</span></div>
      <p className="section-kicker">YOUR ACCOUNT</p>
      <h1 className="page-title">Activity</h1>
      <p className="page-subtitle">Your purchases and any issues you’ve reported.</p>
      {status === "loading" && <div className="catalog-message">Loading your purchases…</div>}
      {status === "error" && <section className="auth-required"><p className="page-subtitle">{error}</p><a className="hero-cta" href="/login?returnTo=%2Factivity">Sign in <span aria-hidden="true">→</span></a></section>}
      {status === "ready" && <>
        {reportNotice && <p className="seller-notice" role="status">{reportNotice}</p>}
        {error && <p className="checkout-error" role="alert">{error}</p>}
        {orders.length === 0
          ? <div className="catalog-message">You haven’t made a purchase yet. <a href="/store">Browse the store.</a></div>
          : <div className="activity-orders">{orders.map((order) => <section className="activity-order" key={order.orderId}>
              <header><span><strong>Order {order.orderId}</strong><small>{new Date(order.createdAt).toLocaleString()}</small></span><strong>{formatPrice(order.total, order.currency)}</strong></header>
              {order.status === "completed" && <button className="report-open order-keys-toggle" type="button" disabled={loadingKeysOrder === order.orderId} onClick={() => void toggleOrderKeys(order.orderId)}>{loadingKeysOrder === order.orderId ? "Loading keys…" : visibleKeysOrder === order.orderId ? "Hide purchased keys" : "View purchased keys"}</button>}
              {visibleKeysOrder === order.orderId && orderKeys[order.orderId] && <div className="purchased-keys">{orderKeys[order.orderId].map(item => <div className="purchased-key" key={item.id}><strong>{item.productName}</strong><code>{item.key}</code></div>)}</div>}
              {refundOrder === order.orderId ? <form className="report-form" onSubmit={(event) => submitRefund(event, order.orderId)}><label className="checkout-field">Refund request reason<textarea required maxLength={1000} value={refundReason} onChange={(event) => setRefundReason(event.target.value)} placeholder="Tell us why you are requesting a refund" /></label><div className="report-actions"><button className="secondary-button" disabled={submitting}>{submitting ? "Sending…" : "Submit request"}</button><button type="button" className="report-cancel" onClick={() => setRefundOrder(null)}>Cancel</button></div></form> : <button type="button" className="report-open" onClick={() => { setError(""); setRefundOrder(order.orderId); }}>Request a refund</button>}
              <div className="activity-items">{order.items.map((item) => <article className="activity-item" key={item.id}>
                  <div className="activity-item-heading"><span><strong>{item.productName}</strong><small>{item.platform} · {item.region} · {publicSeller(item.seller)}</small></span><strong>{formatPrice(item.price, item.currency)}</strong></div>
                  {item.reportStatus
                    ? <div className="report-status"><strong>Ticket #{item.reportId}</strong><span>Issue reported · {item.reportStatus.replace("_", " ")}</span>{item.reportNote && <p>Resolution: {item.reportNote}</p>}</div>
                    : <>
                        {reportItem === item.id
                          ? <form className="report-form" onSubmit={submitReport}>
                              <label className="checkout-field">What went wrong?
                                <select value={issueType} onChange={(event) => setIssueType(event.target.value)}><option value="key_not_working">Key doesn’t work</option><option value="wrong_platform">Wrong platform</option><option value="wrong_region">Wrong region</option><option value="missing_item">Item missing</option><option value="other">Other issue</option></select>
                              </label>
                              <label className="checkout-field">Details
                                <textarea required maxLength={1000} value={message} onChange={(event) => setMessage(event.target.value)} placeholder="Describe the issue" />
                              </label>
                              <div className="report-actions"><button type="submit" className="secondary-button" disabled={submitting}>{submitting ? "Sending…" : "Send report"}</button><button type="button" className="report-cancel" onClick={() => { setReportItem(null); setMessage(""); }}>Cancel</button></div>
                            </form>
                          : <button type="button" className="report-open" onClick={() => { setError(""); setReportItem(item.id); }}>Report an issue</button>}
                      </>}
                </article>)}</div>
            </section>)}</div>}
      </>}
    </main>
  );
}

function SettingsPage() {
  const [account, setAccount] = useState<Account | null>(null);
  const [currentPassword, setCurrentPassword] = useState("");
  const [newPassword, setNewPassword] = useState("");
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [loading, setLoading] = useState(true);
  const [submitting, setSubmitting] = useState(false);

  useEffect(() => {
    fetch("/api/auth/me").then(async (response) => {
      const result = await moneyJSON(response) as { user?: Account; error?: string };
      if (!response.ok) throw new Error(result.error || "Sign in to view settings.");
      setAccount(result.user ?? null);
    }).catch((reason: unknown) => setError(reason instanceof Error ? reason.message : "Could not load settings."))
      .finally(() => setLoading(false));
  }, []);

  const changePassword = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setError("");
    setNotice("");
    setSubmitting(true);
    try {
      const response = await fetch("/api/account/password", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ currentPassword, newPassword }),
      });
      const result = await response.json() as { error?: string };
      if (!response.ok) throw new Error(result.error || "Could not update your password.");
      setCurrentPassword("");
      setNewPassword("");
      setAccount(null);
      setNotice("Your password has been updated. Sign in again to continue.");
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : "Could not update your password.");
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <main className="page-width inner-page account-page">
      <div className="breadcrumbs"><a href="/">Home</a><span>›</span><span>Settings</span></div>
      <p className="section-kicker">YOUR ACCOUNT</p>
      <h1 className="page-title">Settings</h1>
      {loading && <div className="catalog-message">Loading your settings…</div>}
      {!loading && !account && <section className="auth-required"><p className="page-subtitle">{notice || error || "Sign in to manage your settings."}</p><a className="hero-cta" href="/login?returnTo=%2Fsettings">Sign in <span aria-hidden="true">→</span></a></section>}
      {!loading && account && <div className="settings-layout">
        <section className="settings-summary"><h2>Account details</h2><span>Email</span><strong>{account.email}</strong><span>Account type</span><strong>{account.role === "key_seller" ? "Key seller" : account.role === "admin" ? "Admin" : "Buyer"}</strong><span>Balance</span><strong>{formatPrice(account.balance, "EUR")}</strong></section>
        <form className="settings-form" onSubmit={changePassword}>
          <h2>Change password</h2>
          <label className="checkout-field">Current password<input type="password" autoComplete="current-password" required maxLength={72} value={currentPassword} onChange={(event) => setCurrentPassword(event.target.value)} /></label>
          <label className="checkout-field">New password<input type="password" autoComplete="new-password" required minLength={8} maxLength={72} value={newPassword} onChange={(event) => setNewPassword(event.target.value)} /></label>
          <p className="demo-caption">Use at least 8 characters.</p>
          {notice && <p className="seller-notice" role="status">{notice}</p>}
          {error && <p className="checkout-error" role="alert">{error}</p>}
          <button type="submit" className="checkout-button" disabled={submitting}>{submitting ? "Saving…" : "Update password"}</button>
        </form>
      </div>}
    </main>
  );
}

function AdminPage() {
  const [reports, setReports] = useState<AdminReport[]>([]);
  const [filterStatus, setFilterStatus] = useState("open");
  const [search, setSearch] = useState("");
  const [status, setStatus] = useState<RequestStatus>("loading");
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [savingID, setSavingID] = useState<number | null>(null);

  const loadReports = async (nextStatus = filterStatus, nextSearch = search) => {
    const params = new URLSearchParams({ status: nextStatus, q: nextSearch });
    const response = await fetch("/api/admin/reports?" + params.toString());
    const result = await moneyJSON(response) as AdminReport[] | { error?: string };
    if (!response.ok) throw new Error((result as { error?: string }).error || "Could not load support tickets.");
    setReports(result as AdminReport[]);
    setStatus("ready");
  };

  useEffect(() => {
    loadReports().catch((reason: unknown) => {
      setError(reason instanceof Error ? reason.message : "Could not load the admin panel.");
      setStatus("error");
    });
  }, []);

  const filterReports = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setError("");
    setStatus("loading");
    try {
      await loadReports();
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : "Could not filter tickets.");
      setStatus("error");
    }
  };

  const saveReport = async (event: FormEvent<HTMLFormElement>, report: AdminReport) => {
    event.preventDefault();
    setError("");
    setNotice("");
    setSavingID(report.id);
    try {
      const response = await fetch("/api/admin/reports/" + report.id, {
        method: "PATCH",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ status: report.status, note: report.adminNote }),
      });
      const result = await response.json() as { error?: string };
      if (!response.ok) throw new Error(result.error || "Could not update ticket.");
      setNotice("Ticket #" + report.id + " was updated.");
      await loadReports();
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : "Could not update ticket.");
    } finally {
      setSavingID(null);
    }
  };

  const updateReport = (id: number, patch: Partial<AdminReport>) => {
    setReports((current) => current.map((report) => report.id === id ? { ...report, ...patch } : report));
  };

  return (
    <main className="page-width inner-page admin-page">
      <div className="breadcrumbs"><a href="/admin">Admin dashboard</a><span>›</span><span>Support tickets</span></div>
      <p className="section-kicker">MODERATION</p>
      <h1 className="page-title">Support tickets</h1>
      <p className="page-subtitle">Find a report by its ticket number, order ID, buyer email, or product.</p>
      <form className="admin-filters" onSubmit={filterReports}>
        <label className="checkout-field">Status
          <select value={filterStatus} onChange={(event) => setFilterStatus(event.target.value)}><option value="open">Open</option><option value="in_review">In review</option><option value="resolved">Resolved</option><option value="all">All tickets</option></select>
        </label>
        <label className="checkout-field">Search
          <input value={search} onChange={(event) => setSearch(event.target.value)} placeholder="Ticket, order, buyer, or product" />
        </label>
        <button className="secondary-button" type="submit" disabled={status === "loading"}>Search tickets</button>
      </form>
      {notice && <p className="seller-notice" role="status">{notice}</p>}
      {error && <div className="catalog-message catalog-message--error">{error}</div>}
      {status === "loading" && <div className="catalog-message">Loading support tickets…</div>}
      {status === "ready" && reports.length === 0 && <div className="catalog-message">No tickets match this view.</div>}
      {status === "ready" && reports.length > 0 && <div className="admin-report-list">{reports.map((report) => <article className="admin-report" key={report.id}>
          <header><span><strong>Ticket #{report.id}</strong><small>{new Date(report.createdAt).toLocaleString()}</small></span><strong>Order {report.orderId}</strong></header>
          <div className="admin-report-details">
            <p><strong>Buyer</strong><span>{report.buyer}</span></p>
            <p><strong>Item</strong><span>{report.product} · {report.platform} · {report.region}</span></p>
            <p><strong>Seller</strong><span>{publicSeller(report.seller)}</span></p>
            <p><strong>Issue</strong><span>{report.issueType.replaceAll("_", " ")}</span></p>
          </div>
          <blockquote>{report.message}</blockquote>
          <form className="admin-ticket-form" onSubmit={(event) => saveReport(event, report)}>
            <label className="checkout-field">Status
              <select value={report.status} onChange={(event) => updateReport(report.id, { status: event.target.value })}><option value="open">Open</option><option value="in_review">In review</option><option value="resolved">Resolved</option></select>
            </label>
            <label className="checkout-field">Resolution note <span className="demo-caption">Visible to the buyer in Activity</span>
              <textarea maxLength={2000} value={report.adminNote} onChange={(event) => updateReport(report.id, { adminNote: event.target.value })} placeholder="Add an update or explain the resolution" />
            </label>
            <button type="submit" className="checkout-button" disabled={savingID === report.id}>{savingID === report.id ? "Saving…" : "Save ticket"}</button>
          </form>
        </article>)}</div>}
    </main>
  );
}

function ProductPage({ slug }: { slug: string }) {
  const [product, setProduct] = useState<Product | null>(null);
  const [requestStatus, setRequestStatus] = useState<RequestStatus>("loading");
  const [notice, setNotice] = useState("");

  useEffect(() => {
    fetch("/api/products/" + encodeURIComponent(slug))
      .then((response) => {
        if (!response.ok) throw new Error("Product not found");
        return moneyJSON(response) as Promise<Product>;
      })
      .then((data) => {
        setProduct(data);
        setRequestStatus("ready");
      })
      .catch(() => setRequestStatus("error"));
  }, [slug]);

  const [offers,setOffers] = useState<ComparedOffer[]>([]);
  useEffect(() => {
    if (!product) return;
    let active = true;
    fetch("/api/products/" + encodeURIComponent(product.slug) + "/offers")
      .then(response => response.ok ? moneyJSON(response) as Promise<ComparedOffer[]> : Promise.reject())
      .then(data => { if (active) setOffers(data); })
      .catch(() => {
        if (active) setOffers(product.offers.map(o => ({...o, previousPrice:null, priceChangePercent:null, available:true, sellerRating:null})));
      });
    return () => { active = false; };
  }, [product]);
  const featured = offers.find(offer => offer.available);

  const addOffer = (offerId: string) => {
    if (!product) return;
    const cart = getCart();
    if (!cart.some((item) => item.productSlug === product.slug && item.offerId === offerId)) {
      saveCart([...cart, { productSlug: product.slug, offerId }]);
    }
    setNotice("Offer added to your cart.");
  };

  if (requestStatus === "loading") {
    return <main className="page-width inner-page"><div className="catalog-message">Loading product…</div></main>;
  }

  if (requestStatus === "error" || !product) {
    return <main className="page-width inner-page"><div className="breadcrumbs"><a href="/">Home</a><span>›</span><a href="/store">Store</a></div><div className="catalog-message catalog-message--error">This product could not be found. <a href="/store">Browse the store.</a></div></main>;
  }

  return (
    <main className="page-width inner-page">
      <div className="breadcrumbs"><a href="/">Home</a><span>›</span><a href="/store">Store</a><span>›</span><span>{product.name}</span></div>
      <section className="product-detail">
        <div className={"product-detail-cover cover--" + product.cover}>
          <ProductArtwork url={product.imageUrl} alt={`${product.name} cover art`} className="product-artwork product-detail-artwork" />
        </div>
        <div className="product-summary">
          <h1 className="page-title">{product.name}</h1>
          <WishlistButton productSlug={product.slug} />
          <div className="product-attributes">
            <div><Icon name="region"/><strong>{product.region}</strong><small>Check the activation region of your chosen offer</small></div>
            <div><Icon name="Games"/><strong>{product.platform}</strong><small>Platform</small></div>
            <div><Icon name="key"/><strong>Digital key</strong><small>{product.category}</small></div>
          </div>
          <p className="product-description">{product.description}</p>
        </div>
        <aside className="best-offer">
          {featured && <>
            <b>Featured offer</b>
            <strong>{formatPrice(featured.price, featured.currency)}</strong>
            <div className="featured-seller"><strong>{publicSeller(featured.seller)}</strong><small>{featured.region} · {featured.delivery}</small></div>
            <button type="button" className="checkout-button" onClick={()=>addOffer(featured.id)}><Icon name="cart"/>Add to cart</button>
          </>}
          <a className="offer-jump" href="#offers-title">Compare offers ↓</a>
        </aside>
      </section>

      <section className="offers-section" aria-labelledby="offers-title">
        <div className="section-heading"><div><p className="section-kicker">COMPARE SELLERS</p><h2 id="offers-title">Available offers</h2></div><span className="result-count">{product.offers.length} {product.offers.length===1?"offer":"offers"}</span></div>
        {notice && <p className="cart-notice" role="status">{notice} <a href="/cart">View cart</a></p>}
        <SellerOfferList offers={offers} onAddOffer={addOffer} />
      </section>
      <ProductPriceAnalytics product={product} />
      <ProductReviews product={product} />
    </main>
  );
}

function ProductPriceAnalytics({ product }: { product: Product }) {
  const [period, setPeriod] = useState("30d");
  const [history, setHistory] = useState<PricePoint[]>([]);
  const [stats, setStats] = useState<PriceStats | null>(null);
  const [insights, setInsights] = useState<string[]>([]);
  const [busy, setBusy] = useState(true);
  const [error, setError] = useState("");
  const [visible, setVisible] = useState({ low: true, average: true, high: true });
  useEffect(() => {
    let active = true;
    setBusy(true); setError("");
    Promise.all([
      fetch(`/api/products/${encodeURIComponent(product.slug)}/price-history?period=${period}`).then(r => { if (!r.ok) throw new Error("Could not load price history"); return moneyJSON(r) as Promise<PricePoint[]>; }),
      fetch(`/api/products/${encodeURIComponent(product.slug)}/price-statistics?period=${period}`).then(r => { if (!r.ok) throw new Error("Could not load price statistics"); return moneyJSON(r) as Promise<PriceStats>; }),
      fetch(`/api/products/${encodeURIComponent(product.slug)}/price-insights?period=${period}`).then(r => { if (!r.ok) throw new Error("Could not load price insights"); return r.json() as Promise<{ insights: string[] }>; }),
    ]).then(([points, summary, hints]) => { if (active) { setHistory(points); setStats(summary); setInsights(hints.insights); } })
      .catch(reason => { if (active) setError(reason instanceof Error ? reason.message : "Could not load price analytics"); })
      .finally(() => { if (active) setBusy(false); });
    return () => { active = false; };
  }, [product.slug, period]);

  const priceValues = history.flatMap(p => p.available ? [p.lowestPrice, p.averagePrice, p.highestPrice].filter((v): v is bigint => v !== null) : []);
  const { min, max } = bounds(priceValues);
  const chartY = (value: bigint) => 194 - Number(roundedRatio(value - min, 146n, max - min || 1n));
  const pointsFor = (key: "lowestPrice" | "averagePrice" | "highestPrice") => history.map((p, index) => {
    const value = p.available ? p[key] : null;
    if (value === null) return null;
    const x = history.length < 2 ? 50 : 50 + index * 700 / (history.length - 1);
    const y = chartY(value);
    return { x, y, value, date: new Date(p.recordedAt) };
  });
  const line = (key: "lowestPrice" | "averagePrice" | "highestPrice") => pointsFor(key).filter((p): p is NonNullable<typeof p> => p !== null).map(p => `${p.x},${p.y}`).join(" ");
  const hasData = history.some(p => p.available && p.lowestPrice !== null);
  const money = (value: bigint | null | undefined) => value === null || value === undefined ? "—" : formatPrice(value, product.currency);
  return <section className="price-analytics" aria-labelledby="price-analytics-title">
    <div className="price-analytics-heading"><div><p className="section-kicker">PRICE HISTORY</p><h2 id="price-analytics-title">Track the price</h2><p>Recorded marketplace offers over time</p></div><label>Period<select value={period} onChange={event => setPeriod(event.target.value)}><option value="7d">7 days</option><option value="30d">30 days</option><option value="90d">90 days</option><option value="180d">180 days</option><option value="all">All history</option></select></label></div>
    {busy ? <div className="price-chart-state" role="status">Loading price history…</div> : error ? <div className="price-chart-state" role="alert">{error}</div> : !hasData ? <div className="price-chart-state">No recorded price history yet. Tracking begins with the first saved price observation.</div> : <>
      <div className="price-chart-wrap"><div className="price-chart-ylabels"><span>{money(max)}</span><span>{money(roundedRatio(max + min, 1n, 2n))}</span><span>{money(min)}</span></div><svg className="price-history-chart" viewBox="0 0 760 240" role="img" aria-label={`${product.name} marketplace low, average and high prices`}>
        {[36,121,206].map(y => <line key={y} x1="50" x2="750" y1={y} y2={y} className="price-chart-grid" />)}
        {visible.high && <polyline points={line("highestPrice")} className="price-line price-line-high" />}{visible.average && <polyline points={line("averagePrice")} className="price-line price-line-average" />}{visible.low && <polyline points={line("lowestPrice")} className="price-line price-line-low" />}
        {history.map((point,index) => {
          if(!point.available)return null;
          const x=history.length<2?50:50+index*700/(history.length-1);
          return <g key={`${point.recordedAt}-${index}`}><title>{new Date(point.recordedAt).toLocaleString()}: low {money(point.lowestPrice)}, average {money(point.averagePrice)}, high {money(point.highestPrice)}</title>{([['lowestPrice','price-line-low',visible.low],['averagePrice','price-line-average',visible.average],['highestPrice','price-line-high',visible.high]] as const).map(([field,cls,show])=>{const value=point[field];if(!show||value===null)return null;const y=chartY(value);return <circle key={field} cx={x} cy={y} r="3" className={`price-dot ${cls}`}><title>{money(value)} · {new Date(point.recordedAt).toLocaleString()}</title></circle>;})}</g>;
        })}
      </svg><div className="price-chart-dates"><span>{new Date(history[0].recordedAt).toLocaleDateString()}</span><span>{new Date(history[history.length-1].recordedAt).toLocaleDateString()}</span></div></div>
      <div className="price-chart-legend"><label><input type="checkbox" checked={visible.low} onChange={e=>setVisible(v=>({...v,low:e.target.checked}))}/><i className="legend-low"/>Lowest</label><label><input type="checkbox" checked={visible.average} onChange={e=>setVisible(v=>({...v,average:e.target.checked}))}/><i className="legend-average"/>Average</label><label><input type="checkbox" checked={visible.high} onChange={e=>setVisible(v=>({...v,high:e.target.checked}))}/><i className="legend-high"/>Highest</label></div>
    </>}
    <div className="price-analytics-stats"><article><small>Current low</small><strong>{money(stats?.currentLowest)}</strong></article><article><small>Current high</small><strong>{money(stats?.currentHighest)}</strong></article><article><small>Historical low</small><strong>{money(stats?.historicalLowest)}</strong></article><article><small>Historical high</small><strong>{money(stats?.historicalHighest)}</strong></article><article><small>Recorded average</small><strong>{money(stats?.averageRecordedPrice)}</strong></article><article><small>Period change</small><strong>{stats?.percentageChange === null || stats?.percentageChange === undefined ? "—" : `${stats.percentageChange > 0 ? "+" : ""}${stats.percentageChange.toFixed(1)}%`}</strong></article></div>
    {insights.length > 0 && <div className="price-insights"><strong>Price insights</strong>{insights.map((insight,index)=><span key={index}>{insight}</span>)}</div>}
  </section>;
}

function SellerOfferList({ offers, onAddOffer }: { offers: ComparedOffer[]; onAddOffer: (id: string) => void }) {
  const [history,setHistory]=useState<Record<string,{price:bigint;currency:string;available:boolean;recordedAt:string}[]>>({});
  const toggleHistory=async(id:string)=>{if(history[id]){setHistory(v=>{const n={...v};delete n[id];return n})}else{try{const r=await fetch(`/api/offers/${encodeURIComponent(id)}/price-history?limit=20`);if(r.ok){const data=await moneyJSON(r);setHistory(v=>({...v,[id]:data}))}}catch{}}};
  return <div className="offer-list">{offers.map(offer=><article className="offer-comparison" key={offer.id}><div className="seller-mark" aria-hidden="true">{publicSeller(offer.seller).slice(0,1)}</div><div className="seller-info"><strong>{publicSeller(offer.seller)}</strong><span>{offer.region} · {offer.delivery}</span><small>{offer.sellerRating===null?"No rating yet":`Seller rating ${offer.sellerRating.toFixed(1)}/5`}</small></div><div className="offer-price-comparison"><strong>{formatPrice(offer.price,offer.currency)}</strong><small>{offer.previousPrice===null?"No earlier price recorded":`Previous ${formatPrice(offer.previousPrice,offer.currency)}${offer.priceChangePercent===null?"":` · ${offer.priceChangePercent>0?"+":""}${offer.priceChangePercent.toFixed(1)}%`}`}</small></div><span className={offer.available?"offer-availability":"offer-availability unavailable"}>{offer.available?"Available":"Unavailable"}</span><button className="offer-history-toggle" type="button" onClick={()=>void toggleHistory(offer.id)}>{history[offer.id]?"Hide history":"Price history"}</button><button className="secondary-button offer-add" type="button" disabled={!offer.available} onClick={()=>onAddOffer(offer.id)}>Add to cart</button>{history[offer.id]&&<div className="offer-history-items">{history[offer.id].map((p,i)=><span key={`${p.recordedAt}-${i}`}>{formatPrice(p.price,p.currency)} · {new Date(p.recordedAt).toLocaleString()} · {p.available?"Available":"Removed"}</span>)}</div>}</article>)}</div>;
}

function ProductReviews({ product }: { product: Product }) {
  const [data,setData]=useState<ProductReviewsResponse|null>(null);
  const [busy,setBusy]=useState(true);
  const [submitting,setSubmitting]=useState(false);
  const [error,setError]=useState("");
  const [notice,setNotice]=useState("");
  const [itemId,setItemId]=useState("");
  const [rating,setRating]=useState("5");
  const [title,setTitle]=useState("");
  const [body,setBody]=useState("");
  const load=async()=>{try{const response=await fetch(`/api/products/${encodeURIComponent(product.slug)}/reviews`);const result=await readReviewResponse<ProductReviewsResponse>(response);setData(result);setItemId(current=>current||String(result.eligiblePurchases[0]?.itemId||""));setError("");}catch(reason){setError(reason instanceof Error?reason.message:"Could not load reviews")}finally{setBusy(false)}};
  useEffect(()=>{void load();},[product.slug]);
  const submit=async(event:FormEvent<HTMLFormElement>)=>{event.preventDefault();setError("");setNotice("");setSubmitting(true);try{const response=await fetch(`/api/products/${encodeURIComponent(product.slug)}/reviews`,{method:"POST",headers:{"Content-Type":"application/json"},body:JSON.stringify({itemId:Number(itemId),rating:Number(rating),title,body})});await readReviewResponse<{id:number;status:string}>(response);setTitle("");setBody("");setNotice("Thanks for sharing your review.");await load();}catch(reason){setError(reason instanceof Error?reason.message:"Could not publish review")}finally{setSubmitting(false)}};
  return <section className="product-reviews" aria-labelledby="product-reviews-title"><div className="reviews-heading"><div><p className="section-kicker">BUYER FEEDBACK</p><h2 id="product-reviews-title">Customer reviews</h2></div>{data&&<div className="reviews-summary"><strong>{data.averageRating===null?"—":data.averageRating.toFixed(1)} <span aria-hidden="true">★</span></strong><small>{data.reviewCount} {data.reviewCount===1?"review":"reviews"}</small></div>}</div>
    {notice&&<p className="seller-notice" role="status">{notice}</p>}{error&&<p className="checkout-error" role="alert">{error}</p>}
    {busy?<div className="catalog-message">Loading reviews…</div>:<>
      {data?.eligiblePurchases.length?<form className="review-form" onSubmit={event=>void submit(event)}><h3>Review a purchase</h3><p>Reviews are available for completed purchases only.</p><label>Purchased item<select required value={itemId} onChange={event=>setItemId(event.target.value)}>{data.eligiblePurchases.map(purchase=><option key={purchase.itemId} value={purchase.itemId}>Order {purchase.orderId} · {new Date(purchase.purchasedAt).toLocaleDateString()}</option>)}</select></label><div className="review-form-row"><label>Rating<select value={rating} onChange={event=>setRating(event.target.value)}><option value="5">★★★★★ · Excellent</option><option value="4">★★★★☆ · Good</option><option value="3">★★★☆☆ · Okay</option><option value="2">★★☆☆☆ · Poor</option><option value="1">★☆☆☆☆ · Bad</option></select></label><label>Title<input maxLength={100} required value={title} onChange={event=>setTitle(event.target.value)} placeholder="Summarize your experience"/></label></div><label>Your review<textarea maxLength={1000} minLength={1} required value={body} onChange={event=>setBody(event.target.value)} placeholder="How was the purchase?"/></label><button className="checkout-button" type="submit" disabled={submitting}>{submitting?"Publishing…":"Publish review"}</button></form>:<div className="review-purchase-hint">{data?.signedIn?"Reviews unlock after you complete a purchase of this product.":<>Have you bought this product? <a href={`/login?returnTo=${encodeURIComponent(`/product/${product.slug}`)}`}>Sign in</a> to leave a verified review.</>}</div>}
      {data?.reviews.length?<div className="review-list">{data.reviews.map(review=><article className="review-card" key={review.id}><div className="review-card-heading"><strong>{review.title}</strong><span className="review-stars" aria-label={`${review.rating} out of 5 stars`}>{"★".repeat(review.rating)}{"☆".repeat(5-review.rating)}</span></div><div className="review-meta"><span>{review.reviewer} · Verified purchase</span><time dateTime={review.createdAt}>{new Date(review.createdAt).toLocaleDateString()}</time></div><p>{review.body}</p></article>)}</div>:data&&<div className="review-purchase-hint">No reviews yet. Be the first verified buyer to share feedback.</div>}
    </>}</section>;
}

function SearchPage() {
  const query = new URLSearchParams(window.location.search).get("q")?.trim() || "";
  const [products, setProducts] = useState<Product[]>([]);
  const [requestStatus, setRequestStatus] = useState<RequestStatus>("loading");
  const [offset, setOffset] = useState(0);
  const [total, setTotal] = useState(0);

  useEffect(() => {
    if (!query) {
      setProducts([]);
      setTotal(0);
      setRequestStatus("ready");
      return;
    }
    const controller = new AbortController();
    fetch("/api/search?q=" + encodeURIComponent(query) + "&limit=24&offset=" + offset, { signal: controller.signal })
      .then((response) => {
        if (!response.ok) throw new Error("Search request failed");
        setTotal(Number(response.headers.get("X-Total-Count") || 0));
        return moneyJSON(response) as Promise<Product[]>;
      })
      .then((data) => {
        setProducts(data);
        setRequestStatus("ready");
      })
      .catch(() => { if (!controller.signal.aborted) setRequestStatus("error"); });
    return () => controller.abort();
  }, [query, offset]);

  return (
    <main className="page-width inner-page">
      <div className="breadcrumbs"><a href="/">Home</a><span>›</span><span>Search</span></div>
      <div className="page-title-row"><div><p className="section-kicker">SEARCH THE MARKETPLACE</p><h1 className="page-title">{query ? "Results for “" + query + "”" : "Search games"}</h1></div><span className="result-count">{requestStatus === "ready" ? total + (total===1?" result":" results") : ""}</span></div>
      {requestStatus === "loading" && <div className="catalog-message">Searching products…</div>}
      {requestStatus === "error" && <div className="catalog-message catalog-message--error">Search is temporarily unavailable. Please try again.</div>}
      {requestStatus === "ready" && !query && <div className="catalog-message">Enter a game name in the search bar above.</div>}
      {requestStatus === "ready" && query && products.length === 0 && <div className="catalog-message">No matching products yet. Try a shorter name or check the spelling.</div>}
      {requestStatus === "ready" && products.length > 0 && <div className="store-grid search-grid">{products.map((product) => <ProductCard key={product.slug} product={product} />)}</div>}
      {requestStatus === "ready" && total > 24 && <div className="catalog-pagination"><button type="button" disabled={offset === 0} onClick={() => setOffset(Math.max(0, offset - 24))}>Previous</button><span>{Math.floor(offset / 24) + 1} / {Math.ceil(total / 24)}</span><button type="button" disabled={offset + 24 >= total} onClick={() => setOffset(offset + 24)}>Next</button></div>}
    </main>
  );
}

function CartPage() {
  const [cart, setCart] = useState<CartLine[]>(() => getCart());
  const [products, setProducts] = useState<Product[]>([]);
  const [requestStatus, setRequestStatus] = useState<RequestStatus>("loading");

  useEffect(() => {
    fetch("/api/products")
      .then((response) => {
        if (!response.ok) throw new Error("Could not load cart products");
        return moneyJSON(response) as Promise<Product[]>;
      })
      .then((data) => {
        setProducts(data);
        setRequestStatus("ready");
      })
      .catch(() => setRequestStatus("error"));
  }, []);

  const entries = cart.flatMap((line) => {
    const product = products.find((item) => item.slug === line.productSlug);
    const offer = product?.offers.find((item) => item.id === line.offerId);
    return product && offer ? [{ line, product, offer }] : [];
  });
  const total = entries.reduce((sum, entry) => sum + entry.offer.price, 0n);

  const removeLine = (line: CartLine) => {
    const next = cart.filter((item) => item.productSlug !== line.productSlug || item.offerId !== line.offerId);
    setCart(next);
    saveCart(next);
  };

  return (
    <main className="page-width inner-page">
      <div className="breadcrumbs"><a href="/">Home</a><span>›</span><span>Cart</span></div>
      <div className="page-title-row"><div><p className="section-kicker">YOUR SELECTION</p><h1 className="page-title">Shopping cart</h1></div><span className="result-count">{cart.length} {cart.length===1?"item":"items"}</span></div>
      {requestStatus === "loading" && <div className="catalog-message">Loading cart…</div>}
      {requestStatus === "error" && <div className="catalog-message catalog-message--error">The product API is unavailable. Start the Go server to load your cart.</div>}
      {requestStatus === "ready" && entries.length === 0 && <div className="catalog-message">Your cart is empty. <a href="/store">Browse the store.</a></div>}
      {requestStatus === "ready" && entries.length > 0 && (
        <div className="cart-layout">
          <section className="cart-list" aria-label="Cart items">
            {entries.map(({ line, product, offer }) => (
              <article className="cart-item" key={line.productSlug + ":" + line.offerId}>
                <div className={"cart-cover cover--" + product.cover}><ProductArtwork url={product.imageUrl} alt="" className="product-artwork" /><strong>{product.name}</strong></div>
                <div className="cart-item-info"><strong>{product.name}</strong><span>{publicSeller(offer.seller)} · {offer.region}</span><button type="button" className="remove-button" onClick={() => removeLine(line)}>Remove</button></div>
                <strong className="offer-price">{formatPrice(offer.price, offer.currency)}</strong>
              </article>
            ))}
          </section>
          <aside className="order-summary">
            <h2>Order summary</h2>
            <div><span>Items ({entries.length})</span><strong>{formatPrice(total, "EUR")}</strong></div>
            <div className="summary-total"><span>Total</span><strong>{formatPrice(total, "EUR")}</strong></div>
            <a className="checkout-button" href="/checkout">Continue to checkout <span aria-hidden="true">→</span></a>
            <p className="demo-caption">Demo checkout only. No real payment is taken.</p>
          </aside>
        </div>
      )}
    </main>
  );
}

function CheckoutPage() {
  const [cart] = useState<CartLine[]>(() => getCart());
  const submittingRef = useRef(false);
  const [products, setProducts] = useState<Product[]>([]);
  const [requestStatus, setRequestStatus] = useState<RequestStatus>("loading");
  const [authStatus, setAuthStatus] = useState<AuthStatus>("checking");
  const [acknowledgePlatformRegion, setAcknowledgePlatformRegion] = useState(false);
  const [user, setUser] = useState<Account | null>(null);
  const [order, setOrder] = useState<Order | null>(null);
  const [error, setError] = useState("");
  const [submitting, setSubmitting] = useState(false);

  useEffect(() => {
    fetch("/api/auth/me")
      .then(async (response) => {
        if (response.status === 401) {
          setAuthStatus("signed-out");
          return;
        }
        if (!response.ok) throw new Error("Could not verify your account");
        const result = await moneyJSON(response) as { user: Account };
        setUser(result.user);
        setAuthStatus("signed-in");
      })
      .catch(() => setAuthStatus("error"));

    fetch("/api/products")
      .then((response) => {
        if (!response.ok) throw new Error("Could not load checkout products");
        return moneyJSON(response) as Promise<Product[]>;
      })
      .then((data) => {
        setProducts(data);
        setRequestStatus("ready");
      })
      .catch(() => setRequestStatus("error"));
  }, []);

  const entries = cart.flatMap((line) => {
    const product = products.find((item) => item.slug === line.productSlug);
    const offer = product?.offers.find((item) => item.id === line.offerId);
    return product && offer ? [{ line, product, offer }] : [];
  });
  const total = entries.reduce((sum, entry) => sum + entry.offer.price, 0n);

  const attemptSlot = "eneba-checkout:" + user?.id + ":" + JSON.stringify(cart);
  const pending = user && localStorage.getItem(attemptSlot);
  const missingOffers = entries.length !== cart.length;

  const completeCheckout = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (!user || !acknowledgePlatformRegion || submittingRef.current || order) return;
    submittingRef.current = true;
    setError("");
    setSubmitting(true);
    try {
      // Coordinate tabs before sending. A lost response leaves the same key available on reload.
      const key = await navigator.locks.request("eneba-checkout", () => {
        if (JSON.stringify(getCart()) !== JSON.stringify(cart)) throw new Error("Cart changed. Refresh checkout.");
        const saved = localStorage.getItem(attemptSlot);
        if (saved) return saved;
        if (missingOffers) throw new Error("An offer is unavailable. Review your cart.");
        const created = crypto.randomUUID();
        localStorage.setItem(attemptSlot, created);
        return created;
      });
      const response = await fetch("/api/checkout", {
        method: "POST",
        headers: { "Content-Type": "application/json", "Idempotency-Key": key },
        body: JSON.stringify({ items: cart, acknowledgePlatformRegion }),
      });
      const result = await moneyJSON(response);
      if (!response.ok) throw new Error(result.error || "Checkout could not be completed");
      const completedOrder = result as Order;
      setOrder(completedOrder);
      window.dispatchEvent(new CustomEvent("walletchange", { detail: completedOrder.balance }));
      if (localStorage.getItem(attemptSlot) === key) {
        if (JSON.stringify(getCart()) === JSON.stringify(cart)) saveCart([]);
        localStorage.removeItem(attemptSlot);
      }
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : "Checkout could not be completed");
    } finally {
      submittingRef.current = false;
      setSubmitting(false);
    }
  };

  if (order) {
    return (
      <main className="page-width inner-page">
        <div className="breadcrumbs"><a href="/">Home</a><span>›</span><a href="/store">Store</a><span>›</span><span>Order complete</span></div>
        <section className="order-complete">
          <p className="section-kicker">DEMO ORDER COMPLETE</p>
          <h1 className="page-title">Your keys are ready</h1>
          <p className="page-subtitle">Order {order.orderId} · Confirmation for {order.email}</p>
          <div className="delivered-keys">
            {order.items.map((item, index) => (
              <article className="delivered-key" key={order.orderId + "-" + index}>
                <div><strong>{item.productName}</strong><span>{item.platform} · {item.region} · {publicSeller(item.seller)} · {formatPrice(item.price, item.currency)}</span></div>
                <code>{item.key}</code>
              </article>
            ))}
          </div>
          <p className="demo-caption">Your demo balance was used for this order. No real payment was taken.</p>
          <a className="hero-cta" href="/store">Back to store <span aria-hidden="true">→</span></a>
        </section>
      </main>
    );
  }

  const returnTo = encodeURIComponent("/checkout");
  if (authStatus === "checking") {
    return <main className="page-width inner-page"><div className="catalog-message">Checking your account…</div></main>;
  }
  if (authStatus === "signed-out") {
    return (
      <main className="page-width inner-page">
        <div className="breadcrumbs"><a href="/">Home</a><span>›</span><a href="/cart">Cart</a><span>›</span><span>Checkout</span></div>
        <section className="auth-required">
          <p className="section-kicker">SIGN IN REQUIRED</p>
          <h1 className="page-title">Log in to purchase</h1>
          <p className="page-subtitle">Sign in or create an account to complete checkout. Your cart will be waiting.</p>
          <div className="auth-required-actions">
            <a className="hero-cta" href={"/login?returnTo=" + returnTo}>Sign in <span aria-hidden="true">→</span></a>
            <a className="secondary-button" href={"/register?returnTo=" + returnTo}>Create an account</a>
          </div>
        </section>
      </main>
    );
  }
  if (authStatus === "error") {
    return <main className="page-width inner-page"><div className="catalog-message catalog-message--error">Could not verify your account. Please refresh and try again.</div></main>;
  }

  return (
    <main className="page-width inner-page">
      <div className="breadcrumbs"><a href="/">Home</a><span>›</span><a href="/cart">Cart</a><span>›</span><span>Checkout</span></div>
      <div className="page-title-row"><div><p className="section-kicker">SIMULATED PAYMENT</p><h1 className="page-title">Checkout</h1><p className="page-subtitle">No real payment is processed.</p></div></div>
      {requestStatus === "loading" && <div className="catalog-message">Loading checkout…</div>}
      {requestStatus === "error" && <div className="catalog-message catalog-message--error">The product API is unavailable. Start the Go server to continue.</div>}
      {requestStatus === "ready" && cart.length === 0 && <div className="catalog-message">Your cart is empty. <a href="/store">Browse the store.</a></div>}
      {requestStatus === "ready" && cart.length > 0 && (
        <div className="checkout-layout">
          <form className="checkout-form" onSubmit={completeCheckout}>
            <h2>Payment method</h2>
            <div className="payment-wallet"><Icon name="E-money"/><div><strong>My wallet</strong><small>Signed in as {user?.email}</small></div>
              <div><strong>{formatPrice(user?.balance ?? 0n, "EUR")}</strong><a href="/wallet">Add balance</a></div>
            </div>
            <label className="checkout-confirm">
              <input type="checkbox" required checked={acknowledgePlatformRegion} onChange={(event) => setAcknowledgePlatformRegion(event.target.checked)} />
              <span>I understand each digital key is for the platform/console and region listed in the order summary. I’ve checked they match what I can use.</span>
            </label>
            {error && <p className="checkout-error" role="alert">{error}</p>}
            <button type="submit" className="checkout-button" disabled={submitting || !acknowledgePlatformRegion || (missingOffers && !pending)}>{submitting ? "Completing demo order…" : pending ? "Retry checkout" : "Complete simulated checkout"}</button>
            <p className="demo-caption">This demo does not collect card details or charge money.</p>
          </form>
          <aside className="order-summary">
            <h2>Order summary</h2>
            {entries.map(({ line, product, offer }) => (
              <div className="summary-line" key={line.productSlug + ":" + line.offerId}><ProductArtwork url={product.imageUrl} alt="" className="summary-art"/><span>{product.name}<small>{product.platform} · {offer.region} · {publicSeller(offer.seller)}</small></span><strong>{formatPrice(offer.price, offer.currency)}</strong></div>
            ))}
            {missingOffers ? <p role="alert">{pending ? "An offer is no longer listed. Retry the original checkout to recover a completed order." : "An offer is unavailable. Review your cart."}</p> :
              <div className="summary-total"><span>Total</span><strong>{formatPrice(total, "EUR")}</strong></div>}
          </aside>
        </div>
      )}
    </main>
  );
}

export default function App() {
  const apiStatus = useApiStatus();
  const [, refreshLocale] = useState(0);
  useEffect(() => {
    const refresh = () => refreshLocale((version) => version + 1);
    window.addEventListener("localechange", refresh);
    return () => window.removeEventListener("localechange", refresh);
  }, []);
  const pathname = window.location.pathname;
  const isHome = pathname === "/" || pathname === "/index.html";
  const productMatch = pathname.match(/^\/product\/([^\/]+)\/?$/);
  let page = <HomePage />;

  if (productMatch) page = <ProductPage slug={decodeURIComponent(productMatch[1])} />;
  else if (pathname === "/store" || pathname === "/store/") page = <StorePage />;
  else if (pathname === "/wishlist" || pathname === "/wishlist/") page = <WishlistPage />;
  else if (pathname === "/search" || pathname === "/search/") page = <SearchPage />;
  else if (pathname === "/cart" || pathname === "/cart/") page = <CartPage />;
  else if (pathname === "/login" || pathname === "/login/") page = <AccountPage register={false} />;
  else if (pathname === "/register" || pathname === "/register/") page = <AccountPage register />;
  else if (pathname === "/checkout" || pathname === "/checkout/") page = <CheckoutPage />;
  else if (pathname === "/seller" || pathname === "/seller/") page = <SellerPage />;
  else if (pathname === "/wallet" || pathname === "/wallet/") page = <WalletPage />;
  else if (pathname === "/activity" || pathname === "/activity/") page = <ActivityPage />;
  else if (pathname === "/settings" || pathname === "/settings/") page = <SettingsPage />;
  else if (pathname === "/admin" || pathname === "/admin/") page = <AdminDashboard />;
  else if (pathname === "/admin/tickets" || pathname === "/admin/tickets/") page = <AdminPage />;

  return (
    <div className={"storefront" + (isHome ? " storefront--home" : "")}>
      <SiteHeader />
      {page}
      <SiteFooter status={apiStatus} />
    </div>
  );
}

