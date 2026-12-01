import type { FC } from "react";
import { useState, useRef } from "react";
import { Lightbulb, Fan, Plug } from "lucide-react";
import { useLocale } from "../locale";
import type { RelayEntity } from "../schema";
import { Button } from "./ui/button";
import { useTranslation } from "react-i18next";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuTrigger,
  DropdownMenuItem,
  DropdownMenuLabel,
} from "./ui/dropdown-menu";
import { Switch } from "./ui/switch";

import { Label } from "./ui/label";
import { DropdownMenu as DropdownMenuPrimitive } from "radix-ui";
import { Badge } from "./ui/badge";
import { useAuth } from "../AuthContext";
import { apiPath } from "../config";
import { LoginDialog } from "./LoginDialog";
import { RelayConfirmationDialog } from "./RelayConfirmationDialog";

/**
 * RelayGroupControl
 *
 * A reusable component that renders a single composite control (Button + Dropdown)
 * for a group of relay entities (lights, fans or sockets) in a room.
 *
 * Behavior:
 * - If there are no entities of the requested kind, it renders null.
 * - Shows one button with an icon (light bulb, fan or plug).
 * - If one or more relays of that kind are ON, the icon is colored and a badge shows the count.
 * - Clicking the button opens a dropdown listing each relay with a Switch reflecting its state.
 * - Clicking a switch:
 *   - If not logged in -> Shows Login Dialog.
 *   - If logged in:
 *     - If Fan -> Calls API immediately (toggle).
 *     - If Light/Socket & turning OFF -> Shows Confirmation Dialog.
 *     - If Light/Socket & turning ON -> Calls API immediately.
 */
interface RelayGroupControlProps {
  /**
   * All relay entities for the room; the component will filter by `kind`.
   */
  entities: RelayEntity[];
  /**
   * Relay kind to display ("light", "fan" or "socket").
   */
  kind: "light" | "fan" | "socket";
  /**
   * Optional additional class names for the wrapper.
   */
  className?: string;
  /**
   * Optional room id for aria labelling / debugging.
   */
  roomId?: string;
  /**
   * Optional localized room name for display.
   */
  roomName?: string;
}

export const RelayGroupControl: FC<RelayGroupControlProps> = ({
  entities,
  kind,
  className,
  roomId,
  roomName,
}) => {
  const { getName } = useLocale();
  const { user, login } = useAuth();
  const { t } = useTranslation();

  const [open, setOpen] = useState(false);
  const [loginDialogOpen, setLoginDialogOpen] = useState(false);
  const [confirmDialogOpen, setConfirmDialogOpen] = useState(false);

  const pointerTypeRef = useRef('');
  const touchStartY = useRef<number | null>(null);
  const didScrollRef = useRef(false);
  const wasOpenAtTouchStart = useRef(false);

  const handleOpenChange = (newOpen: boolean) => {
    if (pointerTypeRef.current === 'touch' && newOpen) {
      // For touch, ignore Radix's pointerdown-triggered open; touchend handles it.
      pointerTypeRef.current = '';
      return;
    }
    pointerTypeRef.current = '';
    setOpen(newOpen);
  };

  const handleTouchMove = (e: React.TouchEvent) => {
    if (touchStartY.current !== null && Math.abs(e.touches[0].clientY - touchStartY.current) > 10) {
      didScrollRef.current = true;
    }
  };
  const [pendingRelay, setPendingRelay] = useState<{
    id: string;
    localizedName: string;
    targetState: boolean;
  } | null>(null);

  // Filter entities by requested kind.
  const filtered = entities.filter((e) => e.representation === kind);

  if (filtered.length === 0) return null;

  const onCount = filtered.reduce(
    (acc, e) => (e.state === "ON" ? acc + 1 : acc),
    0
  );

  const iconCommon = "w-5 h-5";

  const icon =
    kind === "light" ? (
      <Lightbulb className={iconCommon} />
    ) : kind === "socket" ? (
      <Plug className={iconCommon} />
    ) : (
      <Fan className={`${iconCommon} ${onCount > 0 ? "spin-slow" : ""}`} />
    );

  const ariaLabel =
    kind === "light"
      ? t("Light controls")
      : kind === "socket"
        ? t("Socket controls")
        : t("Fan controls");

  // Accent color logic: apply explicit hex accent when any relay is ON
  const variant = onCount > 0 ? "outlinePrimary" : "outline";

  const executeControl = async (id: string, state: boolean) => {
    try {
      await fetch(apiPath("/api/v1/control-relay"), {
        method: "POST",
        headers: {
          "Content-Type": "application/json",
        },
        body: JSON.stringify({
          id,
          state: state ? "ON" : "OFF",
        }),
      });
      console.log(`Command sent: ${id} -> ${state ? "ON" : "OFF"}`);
    } catch (err) {
      console.error("Failed to control relay", err);
    }
  };

  const handleSwitchClick = (entity: RelayEntity, checked: boolean) => {
    if (!user) {
      setLoginDialogOpen(true);
      return;
    }

    // checked is the NEW state.
    // If we are turning OFF (checked=false) and it is NOT a fan, we ask for confirmation.
    // Spec: "Before turning OFF a light show a dialog"
    // Spec update: "Don't show the confirmation dialog for fan controls."

    const isTurningOff = !checked;
    const isFan = kind === "fan";

    if (isTurningOff && !isFan) {
      setPendingRelay({
        id: entity.id,
        localizedName: getName(entity.localized_name) || entity.id,
        targetState: false,
      });
      setConfirmDialogOpen(true);
    } else {
      // Toggle immediately
      executeControl(entity.id, checked);
    }
  };

  return (
    <div
      className={className}
      onTouchStart={(e) => {
        touchStartY.current = e.touches[0].clientY;
        didScrollRef.current = false;
        wasOpenAtTouchStart.current = open;
      }}
      onTouchMove={handleTouchMove}
      onTouchEnd={() => {
        if (!didScrollRef.current && !wasOpenAtTouchStart.current) {
          setOpen(true);
        }
      }}
    >
      <DropdownMenu modal={true} open={open} onOpenChange={handleOpenChange}>
        <DropdownMenuTrigger asChild>
          <Button
            variant={variant}
            size="sm"
            aria-label={ariaLabel}
            aria-haspopup="menu"
            aria-expanded="false"
            aria-controls={`${roomId ?? "room"}-${kind}-relay-menu`}
            className="relative"
            onPointerDown={(e) => { pointerTypeRef.current = e.pointerType; }}
          >
            {icon}

            {onCount > 0 && (
              <Badge
                variant="default"
                className="absolute -top-2.5 -right-2.5 h-5 min-w-5 px-1 tabular-nums"
              >
                {onCount}
              </Badge>
            )}
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent
          align="end"
          id={`${roomId ?? "room"}-${kind}-relay-menu`}
          role="menu"
        >
          <DropdownMenuLabel className="font-semibold">
            {ariaLabel}
          </DropdownMenuLabel>
          <DropdownMenuPrimitive.Separator />
          {filtered.map((entity) => (
            <DropdownMenuItem
              key={entity.id}
              role="menuitem"
              onSelect={(e) => {
                e.preventDefault();
                handleSwitchClick(entity, !(entity.state === "ON"));
              }}
              className="cursor-pointer"
            >
              <div className="flex items-center space-x-2 justify-between w-full pointer-events-none">
                <Label
                  htmlFor={"switch-" + entity.id}
                  className={`font-normal ${entity.prohibit_control ? "opacity-50" : ""}`}
                >
                  {getName(entity.localized_name) || entity.id}
                </Label>
                <Switch
                  id={"switch-" + entity.id}
                  checked={entity.state === "ON"}
                  disabled={entity.prohibit_control}
                // Switch is visually updated by parent, no need for onCheckedChange here
                // in the controlled context if we handle the row click.
                // But to keep it robust we can leave onCheckedChange or just rely on the Item click.
                // Since we are wrapping it in a click handler, let's make the switch passive or
                // ensure it doesn't double trigger. 
                // Radix DropdownMenuItem handles click. 
                // If we put pointer-events-none on the content, the Item gets the click.
                />
              </div>
            </DropdownMenuItem>
          ))}
        </DropdownMenuContent>
      </DropdownMenu>

      <LoginDialog
        open={loginDialogOpen}
        onOpenChange={setLoginDialogOpen}
        onLogin={login}
      />

      <RelayConfirmationDialog
        open={confirmDialogOpen}
        onOpenChange={setConfirmDialogOpen}
        onConfirm={() => {
          if (pendingRelay) {
            executeControl(pendingRelay.id, pendingRelay.targetState);
          }
          setConfirmDialogOpen(false);
          setPendingRelay(null);
        }}
        entityName={pendingRelay?.localizedName || ""}
        roomName={roomName || roomId || t("the room")}
      />
    </div>
  );
};

export default RelayGroupControl;
