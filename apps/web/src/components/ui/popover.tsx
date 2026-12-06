import { Popover as PopoverPrimitive } from '@base-ui/react/popover';
import React from 'react';
import { useControlAppearanceClass } from './control-appearance';
import { cn } from '../../lib/cn';

export const Popover = PopoverPrimitive.Root;

type PopoverTriggerProps = Omit<
  PopoverPrimitive.Trigger.Props,
  'children' | 'render'
> & {
  children: React.ReactElement;
};

export const PopoverTrigger = React.forwardRef<
  HTMLButtonElement,
  PopoverTriggerProps
>(({ children, ...props }, ref) => (
  <PopoverPrimitive.Trigger ref={ref} render={children} {...props} />
));

PopoverTrigger.displayName = 'PopoverTrigger';

type PopoverContentProps = PopoverPrimitive.Popup.Props &
  Pick<
    PopoverPrimitive.Positioner.Props,
    'align' | 'alignOffset' | 'anchor' | 'side' | 'sideOffset'
  >;

export const PopoverContent = React.forwardRef<
  HTMLDivElement,
  PopoverContentProps
>(
  (
    { align, alignOffset, anchor, className, side, sideOffset = 6, ...props },
    ref,
  ) => {
    // Portalled to body, so it carries the page's control recipe itself.
    const appearance = useControlAppearanceClass();
    return (
      <PopoverPrimitive.Portal>
        <PopoverPrimitive.Positioner
          align={align}
          alignOffset={alignOffset}
          anchor={anchor}
          className='lazu-popup-positioner'
          side={side}
          sideOffset={sideOffset}
        >
          <PopoverPrimitive.Popup
            ref={ref}
            className={cn('lazu-popover-content', appearance, className)}
            {...props}
          />
        </PopoverPrimitive.Positioner>
      </PopoverPrimitive.Portal>
    );
  },
);

PopoverContent.displayName = 'PopoverContent';
