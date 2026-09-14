import { redirect } from "next/navigation";

// The landing is gone: the product is the assistant, and the root opens it.
export default function Root() {
  redirect("/app");
}
