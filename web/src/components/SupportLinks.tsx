import { Coffee, Heart } from "lucide-react";

export default function SupportLinks() {
  return (
    <div className="support-links">
      <a
        className="support-btn kofi"
        href="https://ko-fi.com/nishant19836"
        target="_blank"
        rel="noopener noreferrer"
      >
        <Coffee size={14} /> Ko-fi
      </a>
      <a
        className="support-btn paypal"
        href="https://paypal.me/nishantjha1659"
        target="_blank"
        rel="noopener noreferrer"
      >
        <Heart size={14} /> PayPal
      </a>
    </div>
  );
}
