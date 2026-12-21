import { Tooltip as TooltipPrimitive } from '@base-ui/react/tooltip';
import React from 'react';
import { cn } from '../../lib/cn';

type TooltipProps = {
  /** Which edge of the trigger the popup lines up with; centred by default. */
  align?: TooltipPrimitive.Positioner.Props['align'];
  children: React.ReactElement;
  /** Extra class on the popup, for the rare tooltip that needs the ink
   *  treatment of the health bars' tip rather than the paper one. */
  className?: string;
  content?: React.ReactNode;
  delayDuration?: TooltipPrimitive.Provider.Props['delay'];
  showArrow?: boolean;
  side?: TooltipPrimitive.Positioner.Props['side'];
};

export function Tooltip({
  align,
  children,
  className,
  content,
  delayDuration = 240,
  showArrow: _showArrow,
  side = 'top',
}: TooltipProps) {
  if (!content) {
    return children;
  }

  return (
    <TooltipPrimitive.Provider delay={delayDuration}>
      <TooltipPrimitive.Root>
        <TooltipPrimitive.Trigger render={children} />
        <TooltipPrimitive.Portal>
          <TooltipPrimitive.Positioner
            align={align}
            className='lazu-tooltip-positioner'
            side={side}
            sideOffset={7}
          >
            <TooltipPrimitive.Popup
              className={cn('lazu-tooltip-content', className)}
            >
              {content}
            </TooltipPrimitive.Popup>
          </TooltipPrimitive.Positioner>
        </TooltipPrimitive.Portal>
      </TooltipPrimitive.Root>
    </TooltipPrimitive.Provider>
  );
}

const TooltipContent = React.forwardRef<
  HTMLDivElement,
  TooltipPrimitive.Popup.Props &
    Pick<TooltipPrimitive.Positioner.Props, 'align' | 'side' | 'sideOffset'>
>(({ align, className, side, sideOffset = 7, ...props }, ref) => (
  <TooltipPrimitive.Positioner
    align={align}
    className='lazu-tooltip-positioner'
    side={side}
    sideOffset={sideOffset}
  >
    <TooltipPrimitive.Popup
      ref={ref}
      className={cn('lazu-tooltip-content', className)}
      {...props}
    />
  </TooltipPrimitive.Positioner>
));

TooltipContent.displayName = 'TooltipContent';
