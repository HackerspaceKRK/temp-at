import type { FC, ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { useAuth } from "../AuthContext";
import { Button } from "./ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "./ui/card";

/**
 * Renders its children only for logged-in users; otherwise shows a loading
 * state or a "login required" card. Children that get a 401 from the API
 * should call `invalidateSession()` from useAuth to fall back to the card.
 */
export const AuthGuard: FC<{ children: ReactNode }> = ({ children }) => {
  const { t } = useTranslation();
  const { user, isLoading } = useAuth();

  if (isLoading) {
    return (
      <main className="px-4 py-10 text-center text-muted-foreground">
        {t("Loading...")}
      </main>
    );
  }
  if (!user) {
    return <LoginRequired />;
  }
  return <>{children}</>;
};

export const LoginRequired: FC = () => {
  const { t } = useTranslation();
  const { login } = useAuth();
  return (
    <main className="flex justify-center px-4 py-16">
      <Card className="max-w-md text-center">
        <CardHeader>
          <CardTitle>{t("Login Required")}</CardTitle>
        </CardHeader>
        <CardContent className="flex flex-col items-center gap-4">
          <p className="text-muted-foreground">
            {t("You must be logged in to use this feature.")}
          </p>
          <Button onClick={login}>{t("Log In")}</Button>
        </CardContent>
      </Card>
    </main>
  );
};
