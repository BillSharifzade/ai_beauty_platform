"use client";

import { useEffect, useMemo, useState } from "react";
import { DoubleSide, PlaneGeometry, type Texture } from "three";
import { partKey } from "../config/types";
import type { ProductHandles } from "../handles";
import { creamGeometry, jarGeometry, lidGeometry, sealGeometry } from "./geometry";
import { createImperfectionMap, loadLogoTexture } from "./textures";
import { Part } from "./Part";

/**
 * The cream, in a frosted jar: five parts.
 *
 * The jar is a real cup (outer wall, rim, inner wall, floor) so the cream is
 * seen inside a vessel with thickness, and it is drawn double-sided because a
 * translucent cup seen from outside shows its own inner wall. The cream is a
 * fill, like the shampoo: its pivot is the floor of the jar and scale.y is
 * how full it is. The lid lands last, and the mark lands on the lid.
 */

const ID = "cream";

export function CreamJar({ handles, compact }: { handles: ProductHandles; compact: boolean }) {
  const segments = compact ? 40 : 64;
  const assets = useMemo(
    () => ({
      jar: jarGeometry(segments),
      cream: creamGeometry(segments),
      lid: lidGeometry(segments),
      seal: sealGeometry(segments),
      logoPlane: new PlaneGeometry(0.34, 0.34),
      noise: createImperfectionMap(256),
    }),
    [segments],
  );
  useEffect(
    () => () => {
      assets.jar.dispose();
      assets.cream.dispose();
      assets.lid.dispose();
      assets.seal.dispose();
      assets.logoPlane.dispose();
      assets.noise?.dispose();
    },
    [assets],
  );

  const [logoMap, setLogoMap] = useState<Texture | null>(null);
  useEffect(() => {
    let alive = true;
    void loadLogoTexture("/brand/hb-mark.svg").then((texture) => {
      if (alive) setLogoMap(texture);
      return null;
    });
    return () => {
      alive = false;
    };
  }, []);

  return (
    <>
      <Part id={partKey(ID, "Jar")} handles={handles}>
        <mesh geometry={assets.jar} renderOrder={2}>
          <meshPhysicalMaterial
            color="#fbf1f6"
            transparent
            opacity={0.58}
            depthWrite={false}
            side={DoubleSide}
            roughness={0.32}
            roughnessMap={assets.noise}
            metalness={0}
            clearcoat={0.8}
            clearcoatRoughness={0.18}
            envMapIntensity={0.9}
          />
        </mesh>
      </Part>

      <Part id={partKey(ID, "Cream")} handles={handles}>
        <mesh geometry={assets.cream}>
          <meshPhysicalMaterial
            color="#fbf4f7"
            roughness={0.55}
            roughnessMap={assets.noise}
            metalness={0}
            clearcoat={0.25}
            clearcoatRoughness={0.4}
            sheen={0.6}
            sheenColor="#ffd9ec"
            sheenRoughness={0.6}
            envMapIntensity={0.6}
          />
        </mesh>
      </Part>

      <Part id={partKey(ID, "Seal")} handles={handles}>
        <mesh geometry={assets.seal}>
          <meshStandardMaterial color="#dde1e7" metalness={0.85} roughness={0.3} envMapIntensity={1.1} />
        </mesh>
      </Part>

      <Part id={partKey(ID, "Lid")} handles={handles}>
        <mesh geometry={assets.lid}>
          <meshPhysicalMaterial
            color="#f400a1"
            roughness={0.3}
            roughnessMap={assets.noise}
            metalness={0}
            clearcoat={1}
            clearcoatRoughness={0.14}
            envMapIntensity={1.1}
          />
        </mesh>
      </Part>

      <Part id={partKey(ID, "Lid_Logo")} handles={handles}>
        <mesh geometry={assets.logoPlane} visible={logoMap !== null}>
          <meshPhysicalMaterial
            map={logoMap}
            transparent
            alphaTest={0.3}
            roughness={0.3}
            metalness={0}
            clearcoat={0.6}
            clearcoatRoughness={0.2}
            envMapIntensity={0.8}
            side={DoubleSide}
          />
        </mesh>
      </Part>
    </>
  );
}
